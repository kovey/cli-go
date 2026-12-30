package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSupervisorHandleControlMessage(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := NewDaemon("test-sup-control-msg")
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.pidFile = pidFile
	sup := newDaemonSupervisor(d)
	sup.statePath = daemonStatePath(pidFile)
	sup.state = DaemonState{
		SchemaVersion: daemonStateSchemaVersion,
		AppName:       d.name,
		SupervisorPid: d.pid,
		Status:        "running",
	}

	sup.handleControlMessage(controlMessage{Type: controlTypeStatus, Pid: 999, Ready: true, Healthy: true})
	if sup.state.Ready || sup.state.Healthy || !sup.lastHeartbeat.IsZero() {
		t.Fatalf("stale worker message applied: %+v hb=%v", sup.state, sup.lastHeartbeat)
	}

	d.setChildPid(4242)
	sup.handleControlMessage(controlMessage{Type: controlTypeHello, Pid: 4242})
	if sup.lastHeartbeat.IsZero() || sup.state.LastHeartbeatAt.IsZero() {
		t.Fatal("hello did not update heartbeat")
	}
	loaded, err := LoadDaemonState(pidFile)
	if err != nil {
		t.Fatalf("LoadDaemonState error: %v", err)
	}
	if loaded.SchemaVersion != daemonStateSchemaVersion || loaded.LastHeartbeatAt.IsZero() {
		t.Fatalf("persisted heartbeat state mismatch: %+v", loaded)
	}

	sup.handleControlMessage(controlMessage{
		Type: controlTypeStatus, Pid: 4242, Ready: true, Healthy: false, HealthError: "warming",
	})
	if !sup.state.Ready || sup.state.Healthy || sup.state.LastHealthError != "warming" {
		t.Fatalf("status not applied: %+v", sup.state)
	}
	sup.handleControlMessage(controlMessage{Type: controlTypeStatus, Pid: 4242, Ready: true, Healthy: true})
	if !sup.state.Ready || !sup.state.Healthy || sup.state.LastHealthError != "" {
		t.Fatalf("healthy status not applied: %+v", sup.state)
	}

	sup.handleControlMessage(controlMessage{Type: controlTypeStatus, Pid: 1111, Ready: false, Healthy: false})
	if !sup.state.Ready || !sup.state.Healthy {
		t.Fatalf("wrong pid status applied: %+v", sup.state)
	}
	loaded, err = LoadDaemonState(pidFile)
	if err != nil || !loaded.Ready || !loaded.Healthy {
		t.Fatalf("persisted ready/healthy mismatch: %+v err=%v", loaded, err)
	}

	sup.handleControlMessage(controlMessage{Type: controlTypeExit, Pid: 4242, Reason: "db down"})
	if sup.pendingExitReason != "db down" {
		t.Fatalf("pendingExitReason = %q, want db down", sup.pendingExitReason)
	}
	if got := sup.exitReason(errors.New("signal: killed")); got != "db down" {
		t.Fatalf("exitReason = %q, want db down", got)
	}

	sup.pendingExitReason = ""
	if got := sup.exitReason(nil); got != "worker exited cleanly" {
		t.Fatalf("exitReason(nil) = %q", got)
	}
	if got := sup.exitReason(errors.New("exit status 1")); got != "exit status 1" {
		t.Fatalf("exitReason(exit1) = %q", got)
	}
}

func TestSupervisorCheckHeartbeatKillsWorker(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	helper := startHelper(t, "sleep", true)
	helper.waitReady(t)

	d := NewDaemon("test-sup-heartbeat")
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.pidFile = pidFile
	d.cfg.Daemon.HeartbeatTimeout = 40 * time.Millisecond
	d.setChildPid(helper.pid)

	sup := newDaemonSupervisor(d)
	sup.statePath = daemonStatePath(pidFile)
	sup.state = DaemonState{
		SchemaVersion: daemonStateSchemaVersion,
		AppName:       d.name,
		SupervisorPid: d.pid,
		WorkerPid:     helper.pid,
		Status:        "running",
	}
	sup.lastHeartbeat = time.Now().Add(-time.Second)

	sup.checkHeartbeat()
	if sup.heartbeatTimedOut {
		t.Fatal("heartbeat timed out without a tracked worker")
	}

	sup.workerDone = make(chan error, 1)
	sup.checkHeartbeat()
	if !sup.heartbeatTimedOut {
		t.Fatal("heartbeat timeout not triggered")
	}
	if !strings.Contains(sup.pendingExitReason, "heartbeat timeout after") ||
		!strings.Contains(sup.pendingExitReason, "40ms") {
		t.Fatalf("pendingExitReason = %q, want heartbeat timeout", sup.pendingExitReason)
	}

	_ = helper.wait(t, 2*time.Second)
	if isProcessAlive(helper.pid) {
		t.Fatal("worker still alive after heartbeat timeout")
	}

	reason := sup.pendingExitReason
	sup.onWorkerExit(errors.New("signal: killed"))
	t.Cleanup(sup.clearRestartTimer)
	if sup.state.Status != "backoff" || sup.state.WorkerPid != 0 || sup.state.RestartCount != 1 {
		t.Fatalf("state after heartbeat exit mismatch: %+v", sup.state)
	}
	if sup.state.LastExitError != reason {
		t.Fatalf("LastExitError = %q, want %q", sup.state.LastExitError, reason)
	}
	loaded, err := LoadDaemonState(pidFile)
	if err != nil {
		t.Fatalf("LoadDaemonState error: %v", err)
	}
	if loaded.LastExitError != reason || loaded.Status != "backoff" {
		t.Fatalf("persisted exit state mismatch: %+v", loaded)
	}

	sup.checkHeartbeat()
	if sup.pendingExitReason != reason {
		t.Fatal("checkHeartbeat changed reason after timeout")
	}
}

func TestSupervisorHeartbeatGuardPaths(t *testing.T) {
	resetDebugSafeForTest(t)
	d := NewDaemon("test-sup-heartbeat-guard")
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.cfg.Daemon.HeartbeatTimeout = 20 * time.Millisecond
	sup := newDaemonSupervisor(d)
	sup.workerDone = make(chan error, 1)
	sup.lastHeartbeat = time.Now().Add(-time.Second)

	d.setChildPid(0)
	sup.checkHeartbeat()
	if sup.heartbeatTimedOut {
		t.Fatal("zero child pid should skip heartbeat check")
	}

	d.setChildPid(deadPid(t))
	sup.checkHeartbeat()
	if sup.heartbeatTimedOut {
		t.Fatal("dead child pid should skip heartbeat check")
	}

	sup.heartbeatTimedOut = true
	sup.checkHeartbeat()
	if !sup.heartbeatTimedOut || sup.pendingExitReason != "" {
		t.Fatal("already-timed-out guard should no-op")
	}

	d.cfg.Daemon.HeartbeatTimeout = time.Minute
	d.setChildPid(os.Getpid())
	sup.heartbeatTimedOut = false
	sup.lastHeartbeat = time.Now()
	sup.checkHeartbeat()
	if sup.heartbeatTimedOut {
		t.Fatal("fresh heartbeat should not time out")
	}
}

func TestSupervisorStartControlFailureNonFatal(t *testing.T) {
	log := &captureLogger{}
	d := NewDaemonWithOptions("test-sup-control-fail", WithLogger(log))
	sup := newDaemonSupervisor(d)
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing", "dir"))

	sup.startControl()
	if sup.control != nil || sup.controlMsg != nil {
		t.Fatalf("control should stay nil on failure: %+v", sup.control)
	}
	if d.getControlSocket() != "" {
		t.Fatalf("control socket should stay empty: %q", d.getControlSocket())
	}
	if !log.contains("start control server error") {
		t.Fatalf("control start failure not logged: %v", log.entries)
	}
}

func TestSupervisorControlIntegration(t *testing.T) {
	resetDebugSafeForTest(t)
	ready := filepath.Join(t.TempDir(), "worker.ready")
	t.Setenv(controlHelperEnv, "1")
	t.Setenv(helperReadyEnv, ready)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := NewDaemon("test-supervisor-control")
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.pidFile = pidFile
	d.args = []string{testBinary(t), "-test.run=TestControlHelperProcess"}
	d.cfg.Daemon.HeartbeatTimeout = 10 * time.Second
	d.cfg.Daemon.HeartbeatInterval = 50 * time.Millisecond
	sup := newDaemonSupervisor(d)
	sup.restartInitial = 50 * time.Millisecond
	sup.restartMax = 100 * time.Millisecond
	sup.shutdownTimeout = 2 * time.Second

	errCh, _ := runSupervisorTest(t, d, sup)

	rec := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.allAlive()
	})
	waitForFile(t, ready, 2*time.Second)
	state := waitDaemonState(t, pidFile, func(st *DaemonState) bool {
		return st.SchemaVersion == daemonStateSchemaVersion && st.WorkerPid == rec.worker &&
			st.Status == "running" && st.Ready && st.Healthy && !st.LastHeartbeatAt.IsZero()
	})
	if state.LastReadyError != "" || state.LastHealthError != "" {
		t.Fatalf("unexpected ready/health errors: %+v", state)
	}
	if state.LastStartedAt.IsZero() {
		t.Fatalf("LastStartedAt should be set: %+v", state)
	}

	socketPath := d.getControlSocket()
	if socketPath == "" {
		t.Fatal("control socket path not recorded")
	}
	if _, err := os.Stat(socketPath); err != nil {
		t.Fatalf("control socket missing: %v", err)
	}
	socketDir := filepath.Dir(socketPath)

	d.term()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop")
	}
	if d.getControlSocket() != "" {
		t.Fatal("control socket path not cleared after stop")
	}
	if _, err := os.Stat(socketDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("control dir not cleaned after stop: %v", err)
	}
	if _, err := os.Stat(daemonStatePath(pidFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state file not removed after graceful stop: %v", err)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after graceful stop: %v", err)
	}
}
