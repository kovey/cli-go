package app

import (
	"encoding/json"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"
	"time"
)

const controlHelperEnv = "CLI_GO_CONTROL_HELPER"

type controlHelperWriter struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (w *controlHelperWriter) send(msg controlMessage) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.enc.Encode(msg)
}

func TestControlHelperProcess(t *testing.T) {
	if os.Getenv(controlHelperEnv) != "1" {
		return
	}

	if ready := os.Getenv(helperReadyEnv); ready != "" {
		_ = os.WriteFile(ready, []byte("ready"), 0o644)
	}

	socket := os.Getenv(koControlSocketEnv)
	if socket == "" {
		time.Sleep(20 * time.Second)
		return
	}

	conn, err := net.Dial("unix", socket)
	if err != nil {
		time.Sleep(20 * time.Second)
		return
	}
	defer conn.Close()

	w := &controlHelperWriter{enc: json.NewEncoder(conn)}
	pid := os.Getpid()
	_ = w.send(controlMessage{Type: controlTypeHello, Pid: pid})
	_ = w.send(controlMessage{Type: controlTypeStatus, Pid: pid, Ready: true, Healthy: true})

	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if err := w.send(controlMessage{Type: controlTypeHeartbeat, Pid: pid}); err != nil {
					return
				}
			}
		}
	}()

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	select {
	case <-ch:
		close(stop)
		_ = w.send(controlMessage{Type: controlTypeExit, Pid: pid, Reason: "terminated"})
	case <-time.After(20 * time.Second):
		close(stop)
	}
}
