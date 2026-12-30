package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mustLoadDaemonState(t *testing.T, pidFile string) *DaemonState {
	t.Helper()
	st, err := LoadDaemonState(pidFile)
	if err != nil {
		t.Fatalf("LoadDaemonState error: %v", err)
	}
	return st
}

func TestSupervisorStateTransitions(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := NewDaemon("test-state-transitions")
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.pidFile = pidFile
	sup := newDaemonSupervisor(d)
	sup.statePath = daemonStatePath(pidFile)

	sup.state = DaemonState{
		SchemaVersion:   1,
		AppName:         "stale",
		SupervisorPid:   1,
		Status:          "running",
		Ready:           true,
		Healthy:         true,
		LastReadyError:  "old-ready",
		LastHealthError: "old-health",
		LastHeartbeatAt: time.Now(),
	}
	sup.initState()
	st := mustLoadDaemonState(t, pidFile)
	if st.SchemaVersion != daemonStateSchemaVersion || st.Status != "starting" ||
		st.Ready || st.Healthy || st.LastReadyError != "" || st.LastHealthError != "" ||
		!st.LastHeartbeatAt.IsZero() {
		t.Fatalf("initState mismatch: %+v", st)
	}
	if st.AppName != d.name || st.SupervisorPid != d.pid || st.RestartCount != 0 {
		t.Fatalf("initState identity mismatch: %+v", st)
	}

	sup.state.WorkerPid = 555
	sup.state.Ready = true
	sup.state.Healthy = true
	sup.state.LastReadyError = "r"
	sup.state.LastHealthError = "h"
	sup.pendingExitReason = "worker heartbeat timeout after 5s"
	sup.onWorkerExit(errors.New("signal: killed"))
	sup.clearRestartTimer()
	st = mustLoadDaemonState(t, pidFile)
	if st.Status != "backoff" || st.WorkerPid != 0 || st.RestartCount != 1 ||
		st.LastExitError != "worker heartbeat timeout after 5s" || st.LastExitAt.IsZero() {
		t.Fatalf("onWorkerExit state mismatch: %+v", st)
	}

	sup.markWorkerStopped()
	st = mustLoadDaemonState(t, pidFile)
	if st.Status != "stopping" || st.WorkerPid != 0 {
		t.Fatalf("markWorkerStopped state mismatch: %+v", st)
	}
}

func TestSupervisorStartWorkerState(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "sleep")
	sup := newDaemonSupervisor(d)
	sup.shutdownTimeout = 2 * time.Second
	sup.statePath = daemonStatePath(pidFile)
	sup.state = DaemonState{
		SchemaVersion:   daemonStateSchemaVersion,
		AppName:         d.name,
		SupervisorPid:   d.pid,
		Status:          "backoff",
		Ready:           true,
		Healthy:         true,
		LastReadyError:  "old-ready",
		LastHealthError: "old-health",
		LastHeartbeatAt: time.Now().Add(-time.Hour),
	}
	sup.heartbeatTimedOut = true
	sup.pendingExitReason = "old-reason"

	if err := sup.startWorker(); err != nil {
		t.Fatalf("startWorker error: %v", err)
	}
	t.Cleanup(func() {
		sup.stopWorker()
		removePidFileIfOwned(pidFile, d.pid)
	})

	st := mustLoadDaemonState(t, pidFile)
	if st.SchemaVersion != daemonStateSchemaVersion || st.Status != "running" || st.WorkerPid <= 0 ||
		st.Ready || st.Healthy || st.LastReadyError != "" || st.LastHealthError != "" ||
		st.LastHeartbeatAt.IsZero() || st.LastStartedAt.IsZero() {
		t.Fatalf("startWorker state mismatch: %+v", st)
	}
	if sup.lastHeartbeat.IsZero() || sup.heartbeatTimedOut || sup.pendingExitReason != "" {
		t.Fatalf("watchdog flags not reset: hb=%v timedOut=%v reason=%q",
			sup.lastHeartbeat, sup.heartbeatTimedOut, sup.pendingExitReason)
	}

	sup.stopWorker()
	st = mustLoadDaemonState(t, pidFile)
	if st.Status != "stopping" || st.WorkerPid != 0 {
		t.Fatalf("stopWorker state mismatch: %+v", st)
	}
}

func TestSupervisorStartWorkerFailureState(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "missing", "app.pid")
	d := newSupervisorDaemon(t, pidFile, "sleep")
	sup := newDaemonSupervisor(d)
	sup.statePath = daemonStatePath(pidFile)
	sup.state = DaemonState{
		SchemaVersion: daemonStateSchemaVersion,
		AppName:       d.name,
		SupervisorPid: d.pid,
		Status:        "starting",
		WorkerPid:     999,
	}

	err := sup.startWorker()
	if err == nil || !errors.Is(err, errPidFileWrite) {
		t.Fatalf("startWorker err = %v, want errPidFileWrite", err)
	}
	if sup.state.Status != "backoff" || sup.state.WorkerPid != 0 {
		t.Fatalf("startWorker failure state mismatch: %+v", sup.state)
	}
	if d.getChildPid() != 0 {
		t.Fatalf("child pid not cleared: %d", d.getChildPid())
	}
}
