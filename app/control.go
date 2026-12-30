package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

const koControlSocketEnv = "KO_CLI_CONTROL_SOCKET"

const (
	controlTypeHello     = "hello"
	controlTypeHeartbeat = "heartbeat"
	controlTypeStatus    = "status"
	controlTypeExit      = "exit"
)

var (
	errControlClosed    = errors.New("control client is closed")
	controlDialTimeout  = 2 * time.Second
	controlDialInterval = 20 * time.Millisecond
)

// controlMessage is the newline-delimited JSON payload exchanged between a
// daemon worker and its supervisor over the local control socket.
type controlMessage struct {
	Type        string `json:"type"`
	Pid         int    `json:"pid"`
	Ready       bool   `json:"ready"`
	Healthy     bool   `json:"healthy"`
	ReadyError  string `json:"ready_error,omitempty"`
	HealthError string `json:"health_error,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// controlClient is the worker side of the control channel. Writes are
// serialized so the heartbeat and status goroutines never interleave frames.
type controlClient struct {
	conn   net.Conn
	mu     sync.Mutex
	closed bool
}

func (c *controlClient) send(msg controlMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.conn == nil {
		return errControlClosed
	}

	_, err = c.conn.Write(data)
	return err
}

func (c *controlClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}

	c.closed = true
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func (d *Daemon) controlContext() context.Context {
	if d != nil && d.ctx != nil {
		return d.ctx
	}

	return context.Background()
}

// startControlClient connects the background worker to the supervisor control
// socket advertised in the environment. Any failure only logs a warning so a
// worker still runs without a supervisor control channel.
func (d *Daemon) startControlClient() error {
	path := os.Getenv(koControlSocketEnv)
	if path == "" {
		return nil
	}

	ctx := d.controlContext()
	conn, err := d.dialControlSocket(ctx, path)
	if err != nil {
		d.logWarn("app[%s] connect control socket[%s] error: %s", d.name, path, err)
		return nil
	}

	client := &controlClient{conn: conn}
	d.setControlClient(client)
	if err := client.send(controlMessage{Type: controlTypeHello, Pid: os.Getpid()}); err != nil {
		d.logWarn("app[%s] send control hello error: %s", d.name, err)
		d.closeControlClient()
		return nil
	}

	go d.controlHeartbeatLoop(ctx, client)
	return nil
}

func (d *Daemon) dialControlSocket(ctx context.Context, path string) (net.Conn, error) {
	deadline := time.Now().Add(controlDialTimeout)
	var lastErr error
	for {
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return nil, lastErr
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(controlDialInterval):
		}
	}
}

func (d *Daemon) controlHeartbeatLoop(ctx context.Context, client *controlClient) {
	ticker := time.NewTicker(d.heartbeatInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := client.send(controlMessage{Type: controlTypeHeartbeat, Pid: os.Getpid()}); err != nil {
				return
			}
		}
	}
}

// sendControlStatus publishes the latest readiness/health snapshot to the
// supervisor. It is a no-op when no control channel is connected.
func (d *Daemon) sendControlStatus() {
	client := d.getControlClient()
	if client == nil {
		return
	}

	st := d.ServiceStatus()
	msg := controlMessage{
		Type:        controlTypeStatus,
		Pid:         os.Getpid(),
		Ready:       st.Ready,
		Healthy:     st.Healthy,
		ReadyError:  st.LastReadyError,
		HealthError: st.LastHealthError,
	}
	if err := client.send(msg); err != nil {
		d.logWarn("app[%s] send control status error: %s", d.name, err)
	}
}

func (d *Daemon) sendControlExit() {
	client := d.getControlClient()
	if client == nil {
		return
	}

	if err := d.getChildRunErr(); err != nil {
		if sendErr := client.send(controlMessage{
			Type:   controlTypeExit,
			Pid:    os.Getpid(),
			Reason: err.Error(),
		}); sendErr != nil {
			d.logWarn("app[%s] send control exit error: %s", d.name, sendErr)
		}
	}
}

func (d *Daemon) closeControlClient() {
	d.controlMu.Lock()
	client := d.control
	d.control = nil
	d.controlMu.Unlock()
	if client != nil {
		client.Close()
	}
}

func (d *Daemon) getControlClient() *controlClient {
	d.controlMu.RLock()
	defer d.controlMu.RUnlock()
	return d.control
}

func (d *Daemon) setControlClient(client *controlClient) {
	d.controlMu.Lock()
	d.control = client
	d.controlMu.Unlock()
}

func (d *Daemon) getControlSocket() string {
	d.controlMu.RLock()
	defer d.controlMu.RUnlock()
	return d.controlSocket
}

func (d *Daemon) setControlSocket(path string) {
	d.controlMu.Lock()
	d.controlSocket = path
	d.controlMu.Unlock()
}
