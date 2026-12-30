package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestNextBackoff(t *testing.T) {
	cases := []struct {
		current time.Duration
		max     time.Duration
		want    time.Duration
	}{
		{current: 0, max: 30 * time.Second, want: time.Second},
		{current: time.Second, max: 30 * time.Second, want: 2 * time.Second},
		{current: 2 * time.Second, max: 30 * time.Second, want: 4 * time.Second},
		{current: 16 * time.Second, max: 30 * time.Second, want: 30 * time.Second},
		{current: 30 * time.Second, max: 30 * time.Second, want: 30 * time.Second},
	}

	for _, tc := range cases {
		if got := nextBackoff(tc.current, tc.max); got != tc.want {
			t.Fatalf("nextBackoff(%s, %s) = %s, want %s", tc.current, tc.max, got, tc.want)
		}
	}
}

func TestBackoffAfterExit(t *testing.T) {
	initial := time.Second
	max := 30 * time.Second
	healthy := 60 * time.Second
	want := []time.Duration{
		time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		30 * time.Second,
		30 * time.Second,
	}

	current := time.Duration(0)
	for i, expected := range want {
		current = backoffAfterExit(current, 10*time.Second, healthy, initial, max)
		if current != expected {
			t.Fatalf("step %d backoff = %s, want %s", i, current, expected)
		}
	}

	if got := backoffAfterExit(30*time.Second, 60*time.Second, healthy, initial, max); got != initial {
		t.Fatalf("healthy reset = %s, want %s", got, initial)
	}
	if got := backoffAfterExit(16*time.Second, 61*time.Second, healthy, initial, max); got != initial {
		t.Fatalf("long healthy reset = %s, want %s", got, initial)
	}
}

func newSupervisorDaemon(t *testing.T, pidFile, mode string) *Daemon {
	t.Helper()
	t.Setenv(helperEnv, "1")
	t.Setenv(helperModeEnv, mode)
	d := NewDaemon("test-supervisor-" + mode)
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.pidFile = pidFile
	d.args = []string{testBinary(t), "-test.run=TestHelperProcess"}
	d.cfg.Daemon.HeartbeatTimeout = 30 * time.Second
	return d
}

func TestSupervisorAcquirePidRunning(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := writePidFile(pidFile, pidRecord{supervisor: os.Getpid()}); err != nil {
		t.Fatal(err)
	}

	d := newSupervisorDaemon(t, pidFile, "sleep")
	sup := newDaemonSupervisor(d)
	if err := sup.run(); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("supervisor run err = %v, want running", err)
	}
	if _, err := os.Stat(pidFile); err != nil {
		t.Fatalf("existing pid file should remain: %v", err)
	}
}

func TestSupervisorRestartsWorker(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "exit1")
	sup := newDaemonSupervisor(d)
	sup.restartInitial = 30 * time.Millisecond
	sup.restartMax = 80 * time.Millisecond
	sup.healthyUptime = 10 * time.Second
	sup.shutdownTimeout = time.Second

	done := make(chan error, 1)
	go func() { done <- sup.run() }()

	first := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && isProcessAlive(rec.worker)
	})
	restarted := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.worker != first.worker && isProcessAlive(rec.worker)
	})
	if restarted.worker == first.worker {
		t.Fatal("worker pid did not change after restart")
	}

	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop after cancel")
	}

	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after supervisor exit: %v", err)
	}
}

func TestSupervisorGracefulStop(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	ready := filepath.Join(t.TempDir(), "worker.ready")
	t.Setenv(helperReadyEnv, ready)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "term")
	sup := newDaemonSupervisor(d)
	sup.restartInitial = 50 * time.Millisecond
	sup.restartMax = 100 * time.Millisecond
	sup.shutdownTimeout = 2 * time.Second

	done := make(chan error, 1)
	go func() { done <- sup.run() }()

	rec := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.allAlive()
	})
	waitForFile(t, ready, 2*time.Second)

	start := time.Now()
	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop after cancel")
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("graceful stop took too long: %s", elapsed)
	}
	if isProcessAlive(rec.worker) {
		t.Fatalf("worker[%d] still alive after graceful stop", rec.worker)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after graceful stop: %v", err)
	}
}

func TestSupervisorStopTimeoutKillsWorker(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	ready := filepath.Join(t.TempDir(), "worker.ready")
	t.Setenv(helperReadyEnv, ready)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "ignore-term")
	sup := newDaemonSupervisor(d)
	sup.restartInitial = 50 * time.Millisecond
	sup.restartMax = 100 * time.Millisecond
	sup.shutdownTimeout = 150 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- sup.run() }()

	rec := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.allAlive()
	})
	waitForFile(t, ready, 2*time.Second)

	start := time.Now()
	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop after cancel")
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("supervisor returned before shutdown timeout: %s", elapsed)
	}
	if isProcessAlive(rec.worker) {
		t.Fatalf("worker[%d] still alive after SIGKILL timeout", rec.worker)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after timeout kill: %v", err)
	}
}

func TestSupervisorContextCancelStopsWorker(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	ready := filepath.Join(t.TempDir(), "worker.ready")
	t.Setenv(helperReadyEnv, ready)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "sleep")
	sup := newDaemonSupervisor(d)
	sup.shutdownTimeout = 2 * time.Second

	done := make(chan error, 1)
	go func() { done <- sup.run() }()

	rec := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.allAlive()
	})
	waitForFile(t, ready, 2*time.Second)

	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop after cancel")
	}
	if isProcessAlive(rec.worker) {
		t.Fatalf("worker[%d] still alive after cancel", rec.worker)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after cancel: %v", err)
	}
}

func TestSupervisorHandleSignal(t *testing.T) {
	d := NewDaemon("test-supervisor-signal")
	serv := &reloadServ{}
	d.serv = serv
	sup := newDaemonSupervisor(d)

	if sup.handleSignal(syscall.SIGUSR1) {
		t.Fatal("SIGUSR1 without worker should not terminate")
	}
	if atomic.LoadInt32(&serv.reloads) != 1 {
		t.Fatalf("reload count = %d, want 1", serv.reloads)
	}
	if sup.handleSignal(syscall.SIGUSR2) {
		t.Fatal("SIGUSR2 without worker should not terminate")
	}
	if atomic.LoadInt32(&serv.reloads) != 1 {
		t.Fatalf("SIGUSR2 changed reload count: %d", serv.reloads)
	}

	mark := filepath.Join(t.TempDir(), "forward.mark")
	helper := startHelper(t, "usr1", true, helperMarkEnv+"="+mark)
	helper.waitReady(t)
	d2 := NewDaemon("test-supervisor-forward")
	d2.serv = &reloadServ{}
	d2.setChildPid(helper.pid)
	sup2 := newDaemonSupervisor(d2)
	if sup2.handleSignal(syscall.SIGUSR1) {
		t.Fatal("SIGUSR1 forward should not terminate supervisor")
	}
	waitForFile(t, mark, 2*time.Second)

	if !sup.handleSignal(syscall.SIGTERM) {
		t.Fatal("SIGTERM should terminate supervisor")
	}
	if d.Context().Err() == nil {
		t.Fatal("context should be canceled after SIGTERM")
	}
}
