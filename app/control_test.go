package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func drainControlMessages(ch <-chan controlMessage) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func waitForControlStatus(t *testing.T, ch <-chan controlMessage, cond func(controlMessage) bool, timeout time.Duration) controlMessage {
	t.Helper()
	deadline := time.After(timeout)
	var last controlMessage
	for {
		select {
		case msg := <-ch:
			if msg.Type != controlTypeStatus {
				continue
			}
			last = msg
			if cond(msg) {
				return msg
			}
		case <-deadline:
			t.Fatalf("control status condition not met within %s: last=%+v", timeout, last)
		}
	}
}

func TestStartControlClientNoEnvAndDialFailure(t *testing.T) {
	t.Setenv(koControlSocketEnv, "")
	d := NewDaemon("test-control-noenv")
	d.isBackground = true
	if err := d.startControlClient(); err != nil {
		t.Fatalf("startControlClient without env error: %v", err)
	}
	if d.getControlClient() != nil {
		t.Fatal("control client should be nil without env")
	}
	d.sendControlStatus()
	d.sendControlExit()

	oldTimeout, oldInterval := controlDialTimeout, controlDialInterval
	controlDialTimeout = 60 * time.Millisecond
	controlDialInterval = 10 * time.Millisecond
	t.Cleanup(func() {
		controlDialTimeout = oldTimeout
		controlDialInterval = oldInterval
	})

	log := &captureLogger{}
	failDaemon := NewDaemonWithOptions("test-control-dial-fail", WithLogger(log))
	failDaemon.isBackground = true
	t.Setenv(koControlSocketEnv, filepath.Join(t.TempDir(), "missing.sock"))
	if err := failDaemon.startControlClient(); err != nil {
		t.Fatalf("startControlClient dial failure error: %v", err)
	}
	if failDaemon.getControlClient() != nil {
		t.Fatal("control client should stay nil after dial failure")
	}
	if !log.contains("connect control socket") {
		t.Fatalf("dial failure not logged: %v", log.entries)
	}
}

func TestControlClientIntegration(t *testing.T) {
	msgCh := make(chan controlMessage, 64)
	srv, err := startControlServer(msgCh, &captureLogger{})
	if err != nil {
		t.Fatalf("startControlServer error: %v", err)
	}
	t.Cleanup(srv.Close)

	t.Setenv(koControlSocketEnv, srv.Path())
	d := NewDaemon("test-control-client")
	d.isBackground = true
	d.cfg.Daemon.HeartbeatInterval = 20 * time.Millisecond
	if err := d.startControlClient(); err != nil {
		t.Fatalf("startControlClient error: %v", err)
	}
	if d.getControlClient() == nil {
		t.Fatal("control client not stored after connect")
	}
	d.sendControlStatus()

	seen := map[string]bool{}
	deadline := time.After(2 * time.Second)
	for !(seen[controlTypeHello] && seen[controlTypeStatus] && seen[controlTypeHeartbeat]) {
		select {
		case msg := <-msgCh:
			if msg.Pid != os.Getpid() {
				t.Fatalf("message pid = %d, want %d", msg.Pid, os.Getpid())
			}
			seen[msg.Type] = true
		case <-deadline:
			t.Fatalf("missing control messages, seen=%v", seen)
		}
	}

	d.term()
	time.Sleep(60 * time.Millisecond)
	d.closeControlClient()
	if d.getControlClient() != nil {
		t.Fatal("control client not cleared after close")
	}
	drainControlMessages(msgCh)
	time.Sleep(60 * time.Millisecond)
	select {
	case msg := <-msgCh:
		t.Fatalf("heartbeat continued after cancel/close: %+v", msg)
	default:
	}
}

func TestSendControlStatusAndExit(t *testing.T) {
	msgCh := make(chan controlMessage, 64)
	srv, err := startControlServer(msgCh, &captureLogger{})
	if err != nil {
		t.Fatalf("startControlServer error: %v", err)
	}
	t.Cleanup(srv.Close)

	t.Setenv(koControlSocketEnv, srv.Path())
	d := NewDaemon("test-control-status")
	d.isBackground = true
	d.cfg.Daemon.HeartbeatInterval = time.Hour
	if err := d.startControlClient(); err != nil {
		t.Fatalf("startControlClient error: %v", err)
	}
	defer d.term()
	t.Cleanup(d.closeControlClient)

	hello := collectControlMessages(t, msgCh, 1, 2*time.Second)
	if hello[0].Type != controlTypeHello || hello[0].Pid != os.Getpid() {
		t.Fatalf("hello mismatch: %+v", hello[0])
	}

	d.healthMu.Lock()
	d.status = ServiceStatus{Ready: true, Healthy: false, LastHealthError: "db down"}
	d.healthMu.Unlock()
	d.sendControlStatus()
	status := collectControlMessages(t, msgCh, 1, 2*time.Second)
	if status[0].Type != controlTypeStatus || !status[0].Ready || status[0].Healthy ||
		status[0].HealthError != "db down" || status[0].ReadyError != "" {
		t.Fatalf("status message mismatch: %+v", status[0])
	}

	d.setChildRunErr(errors.New("boom"))
	d.sendControlExit()
	exit := collectControlMessages(t, msgCh, 1, 2*time.Second)
	if exit[0].Type != controlTypeExit || exit[0].Reason != "boom" || exit[0].Pid != os.Getpid() {
		t.Fatalf("exit message mismatch: %+v", exit[0])
	}

	d.setChildRunErr(nil)
	d.sendControlExit()
	select {
	case msg := <-msgCh:
		t.Fatalf("clean exit should not send exit message: %+v", msg)
	case <-time.After(60 * time.Millisecond):
	}
}

func TestHeartbeatAccessors(t *testing.T) {
	legacy := NewDaemon("hb-legacy")
	if legacy.heartbeatInterval() != defaultHeartbeatInterval || legacy.heartbeatTimeout() != defaultHeartbeatTimeout {
		t.Fatalf("legacy heartbeat = %s/%s", legacy.heartbeatInterval(), legacy.heartbeatTimeout())
	}

	cfg := DefaultConfig()
	cfg.Daemon.HeartbeatInterval = 30 * time.Millisecond
	cfg.Daemon.HeartbeatTimeout = 90 * time.Millisecond
	d := NewDaemonWithOptions("hb-cfg", WithConfig(cfg))
	if d.heartbeatInterval() != 30*time.Millisecond || d.heartbeatTimeout() != 90*time.Millisecond {
		t.Fatalf("configured heartbeat = %s/%s", d.heartbeatInterval(), d.heartbeatTimeout())
	}
}

type bareBlockingServ struct {
	bareServ
	started chan struct{}
}

func (s *bareBlockingServ) Run(a AppInterface) error {
	close(s.started)
	<-a.Context().Done()
	return nil
}

func TestBareServReadyHealthyControlSync(t *testing.T) {
	resetDebugSafeForTest(t)
	msgCh := make(chan controlMessage, 64)
	srv, err := startControlServer(msgCh, &captureLogger{})
	if err != nil {
		t.Fatalf("startControlServer error: %v", err)
	}
	t.Cleanup(srv.Close)

	t.Setenv(koControlSocketEnv, srv.Path())
	cfg := DefaultConfig()
	cfg.Daemon.HealthCheckInterval = 10 * time.Millisecond
	cfg.Daemon.HeartbeatInterval = 50 * time.Millisecond
	d := NewDaemonWithOptions("test-bare-control", WithConfig(cfg))
	serv := &bareBlockingServ{started: make(chan struct{})}
	d.serv = serv
	d.isBackground = true

	done := make(chan error, 1)
	go func() { done <- d.runApp() }()
	select {
	case <-serv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("bare service did not start")
	}

	status := waitForControlStatus(t, msgCh, func(msg controlMessage) bool {
		return msg.Ready && msg.Healthy && msg.ReadyError == "" && msg.HealthError == ""
	}, 2*time.Second)
	if status.Pid != os.Getpid() {
		t.Fatalf("status pid = %d, want %d", status.Pid, os.Getpid())
	}

	st := d.ServiceStatus()
	if !st.Ready || !st.Healthy || st.LastReadyError != "" || st.LastHealthError != "" || st.CheckedAt.IsZero() {
		t.Fatalf("bare service status not ready/healthy: %+v", st)
	}

	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runApp error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runApp did not stop")
	}
	if d.getControlClient() != nil {
		t.Fatal("control client not closed after shutdown")
	}
}
