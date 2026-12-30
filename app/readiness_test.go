package app

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func startReadinessChild(t *testing.T) *exec.Cmd {
	t.Helper()
	t.Setenv(helperEnv, "1")
	t.Setenv(helperModeEnv, "sleep")
	cmd := exec.Command(testBinary(t), "-test.run=TestHelperProcess")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start readiness helper error: %v", err)
	}

	t.Cleanup(func() {
		_ = signalProcess(cmd.Process.Pid, syscall.SIGKILL, true)
		deadline := time.Now().Add(2 * time.Second)
		for isProcessAlive(cmd.Process.Pid) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
	})
	return cmd
}

func TestWaitDaemonStartedRequiresReadyTimeout(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	cmd := startReadinessChild(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := writePidFile(pidFile, pidRecord{supervisor: cmd.Process.Pid, worker: cmd.Process.Pid}); err != nil {
		t.Fatal(err)
	}
	state := DaemonState{
		SchemaVersion: daemonStateSchemaVersion,
		AppName:       "readiness-timeout",
		SupervisorPid: cmd.Process.Pid,
		WorkerPid:     cmd.Process.Pid,
		Status:        "running",
		Ready:         false,
	}
	if err := writeDaemonState(daemonStatePath(pidFile), &state); err != nil {
		t.Fatal(err)
	}

	d := NewDaemonWithOptions("readiness-timeout",
		WithOutput(&bytes.Buffer{}),
		WithDaemonConfig(DaemonConfig{
			StartTimeout:      180 * time.Millisecond,
			StartPollInterval: 10 * time.Millisecond,
		}),
	)
	d.serv = &testServ{}
	d.pidFile = pidFile
	d.setCmd(cmd)

	start := time.Now()
	err := d.waitDaemonStarted()
	if err == nil || !strings.Contains(err.Error(), "timeout") || !strings.Contains(err.Error(), "readiness") {
		t.Fatalf("waitDaemonStarted err = %v, want timeout with readiness", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("waitDaemonStarted returned before timeout: %s", elapsed)
	}
	if _, statErr := readPidFile(pidFile); statErr == nil {
		t.Fatal("timed out pid file should have been cleaned")
	}
}

func TestWaitDaemonStartedBecomesReady(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	cmd := startReadinessChild(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := writePidFile(pidFile, pidRecord{supervisor: cmd.Process.Pid, worker: cmd.Process.Pid}); err != nil {
		t.Fatal(err)
	}
	state := DaemonState{
		SchemaVersion: daemonStateSchemaVersion,
		AppName:       "readiness-ok",
		SupervisorPid: cmd.Process.Pid,
		WorkerPid:     cmd.Process.Pid,
		Status:        "starting",
		Ready:         false,
	}
	if err := writeDaemonState(daemonStatePath(pidFile), &state); err != nil {
		t.Fatal(err)
	}

	out := &bytes.Buffer{}
	d := NewDaemonWithOptions("readiness-ok",
		WithOutput(out),
		WithDaemonConfig(DaemonConfig{
			StartTimeout:      2 * time.Second,
			StartPollInterval: 10 * time.Millisecond,
		}),
	)
	d.serv = &testServ{}
	d.pidFile = pidFile
	d.setCmd(cmd)

	done := make(chan error, 1)
	go func() { done <- d.waitDaemonStarted() }()

	select {
	case err := <-done:
		t.Fatalf("waitDaemonStarted returned before ready: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	state.Ready = true
	if err := writeDaemonState(daemonStatePath(pidFile), &state); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("waitDaemonStarted after ready error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("waitDaemonStarted did not finish after ready")
	}
	if !strings.Contains(out.String(), "started") {
		t.Fatalf("success output missing started: %q", out.String())
	}
}
