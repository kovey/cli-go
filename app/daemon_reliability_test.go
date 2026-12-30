package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kovey/cli-go/util"
)

const (
	helperEnv      = "CLI_GO_HELPER"
	helperModeEnv  = "CLI_GO_HELPER_MODE"
	helperReadyEnv = "CLI_GO_HELPER_READY"
	helperMarkEnv  = "CLI_GO_HELPER_MARK"
)

func writeHelperReady() {
	path := os.Getenv(helperReadyEnv)
	if path != "" {
		_ = os.WriteFile(path, []byte("ready"), 0o644)
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		return
	}

	switch os.Getenv(helperModeEnv) {
	case "exit-immediately":
		os.Exit(0)
	case "exit1":
		time.Sleep(50 * time.Millisecond)
		os.Exit(1)
	case "exit0":
		time.Sleep(50 * time.Millisecond)
		os.Exit(0)
	case "sleep":
		writeHelperReady()
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "term":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
		writeHelperReady()
		select {
		case <-ch:
			os.Exit(0)
		case <-time.After(30 * time.Second):
			os.Exit(0)
		}
	case "ignore-term":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM)
		writeHelperReady()
		<-ch
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "usr1":
		ch := make(chan os.Signal, 2)
		signal.Notify(ch, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGTERM)
		writeHelperReady()
		for sig := range ch {
			if sig == syscall.SIGTERM || sig == os.Interrupt {
				os.Exit(0)
			}
			mark := os.Getenv(helperMarkEnv)
			if mark != "" {
				_ = os.WriteFile(mark, []byte(sig.String()), 0o644)
			}
		}
	default:
		os.Exit(0)
	}
}

type helperProc struct {
	cmd       *exec.Cmd
	pid       int
	readyPath string
	done      chan struct{}
	err       error
}

func testBinary(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable error: %v", err)
	}
	return exe
}

func startHelper(t *testing.T, mode string, setsid bool, extraEnv ...string) *helperProc {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "helper.ready")
	cmd := exec.Command(testBinary(t), "-test.run=TestHelperProcess")
	cmd.Env = append(os.Environ(), helperEnv+"=1", helperModeEnv+"="+mode, helperReadyEnv+"="+ready)
	cmd.Env = append(cmd.Env, extraEnv...)
	if setsid {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}

	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper[%s] error: %v", mode, err)
	}

	p := &helperProc{
		cmd:       cmd,
		pid:       cmd.Process.Pid,
		readyPath: ready,
		done:      make(chan struct{}),
	}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()

	t.Cleanup(func() {
		_ = syscall.Kill(-p.pid, syscall.SIGKILL)
		_ = syscall.Kill(p.pid, syscall.SIGKILL)
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
		}
	})
	return p
}

func (p *helperProc) wait(t *testing.T, timeout time.Duration) error {
	t.Helper()
	select {
	case <-p.done:
		return p.err
	case <-time.After(timeout):
		t.Fatalf("helper[%d] did not exit within %s", p.pid, timeout)
		return nil
	}
}

func (p *helperProc) waitReady(t *testing.T) {
	t.Helper()
	waitForFile(t, p.readyPath, 3*time.Second)
}

func deadPid(t *testing.T) int {
	t.Helper()
	p := startHelper(t, "exit-immediately", false)
	_ = p.wait(t, 3*time.Second)
	return p.pid
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("file[%s] not ready within %s", path, timeout)
}

func fakeArgsNoGoRun(t *testing.T) {
	t.Helper()
	oldArgs := os.Args
	os.Args = []string{"/usr/bin/cli"}
	t.Cleanup(func() { os.Args = oldArgs })
}

func newTestDaemon(name, pidFile string) *Daemon {
	d := NewDaemon(name)
	d.serv = &testServ{}
	d.pid = os.Getpid()
	d.pidFile = pidFile
	return d
}

func waitPidRecord(t *testing.T, path string, cond func(pidRecord) bool) pidRecord {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rec, err := readPidFile(path)
		if err == nil && cond(rec) {
			return rec
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pid file[%s] did not match condition within 3s", path)
	return pidRecord{}
}

func TestDaemonStartPrecheckStaleAndCorrupt(t *testing.T) {
	fakeArgsNoGoRun(t)
	dead := deadPid(t)
	dir := t.TempDir()

	stale := filepath.Join(dir, "stale.pid")
	if err := os.WriteFile(stale, []byte(fmt.Sprintf("%d-%d", dead, dead)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := daemonStartPrecheck("app", stale); err != nil {
		t.Fatalf("stale precheck error: %v", err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale pid file not removed: %v", err)
	}

	corrupt := filepath.Join(dir, "corrupt.pid")
	if err := os.WriteFile(corrupt, []byte("not-a-pid"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := daemonStartPrecheck("app", corrupt); err != nil {
		t.Fatalf("corrupt precheck error: %v", err)
	}
	if _, err := os.Stat(corrupt); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corrupt pid file not removed: %v", err)
	}

	if err := daemonStartPrecheck("app", filepath.Join(dir, "absent.pid")); err != nil {
		t.Fatalf("missing pid file precheck error: %v", err)
	}
}

func TestDaemonStartPrecheckPermissionError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read unreadable files")
	}
	fakeArgsNoGoRun(t)
	path := filepath.Join(t.TempDir(), "perm.pid")
	if err := os.WriteFile(path, []byte("123"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

	if err := daemonStartPrecheck("app", path); err == nil {
		t.Fatal("precheck should return permission error")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unreadable pid file should not be removed: %v", err)
	}
}

func TestDaemonStartPrecheckActiveRecords(t *testing.T) {
	fakeArgsNoGoRun(t)
	dead := deadPid(t)
	dir := t.TempDir()

	path := filepath.Join(dir, "active.pid")
	content := fmt.Sprintf("%d-%d", os.Getpid(), dead)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	err := daemonStartPrecheck("app", path)
	if err == nil || !strings.Contains(err.Error(), "is running") {
		t.Fatalf("active supervisor precheck err = %v, want is running", err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil || string(data) != content {
		t.Fatalf("active pid file changed: %q err=%v", string(data), readErr)
	}

	legacy := filepath.Join(dir, "legacy.pid")
	if err := os.WriteFile(legacy, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	err = daemonStartPrecheck("app", legacy)
	if err == nil || !strings.Contains(err.Error(), "is running") {
		t.Fatalf("active legacy precheck err = %v, want is running", err)
	}

	helper := startHelper(t, "sleep", true)
	helper.waitReady(t)
	workerOnly := filepath.Join(dir, "worker.pid")
	if err := os.WriteFile(workerOnly, []byte(fmt.Sprintf("%d-%d", dead, helper.pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	err = daemonStartPrecheck("app", workerOnly)
	if err == nil || !strings.Contains(err.Error(), "is running") {
		t.Fatalf("active worker precheck err = %v, want is running", err)
	}
}

func TestDaemonStartPrecheckGoRunPathDetection(t *testing.T) {
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })

	os.Args = []string{filepath.Join(os.TempDir(), "installed", "cli")}
	if util.IsRunWithGoRunCmd() {
		t.Fatal("ordinary temp path must not be treated as go run")
	}
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := daemonStartPrecheck("app", pidFile); err != nil {
		t.Fatalf("ordinary temp path precheck error: %v", err)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precheck should not create pid file: %v", err)
	}

	os.Args = []string{filepath.Join(os.TempDir(), "go-build-abc", "b001", "exe", "cli")}
	if !util.IsRunWithGoRunCmd() {
		t.Fatal("go-build path must be treated as go run")
	}
	err := daemonStartPrecheck("app", pidFile)
	if err == nil || !strings.Contains(err.Error(), "go run") {
		t.Fatalf("go-build precheck err = %v, want go run error", err)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("go run precheck should not create pid file: %v", err)
	}
}

func TestWaitDaemonStartedEarlyExit(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	d := NewDaemon("test-wait-early")
	d.serv = &testServ{}
	d.pidFile = filepath.Join(t.TempDir(), "app.pid")
	d.args = []string{testBinary(t), "-test.run=TestHelperProcess"}
	t.Setenv(helperEnv, "1")
	t.Setenv(helperModeEnv, "exit-immediately")

	if err := d.doRun(); err != nil {
		t.Fatalf("doRun error: %v", err)
	}
	oldTimeout := daemonStartTimeout
	daemonStartTimeout = 2 * time.Second
	t.Cleanup(func() { daemonStartTimeout = oldTimeout })

	if err := d.waitDaemonStarted(); err == nil {
		t.Fatal("waitDaemonStarted should fail when child exits immediately")
	}
}

func TestWaitDaemonStartedTimeout(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	d := NewDaemon("test-wait-timeout")
	d.serv = &testServ{}
	d.pidFile = filepath.Join(t.TempDir(), "app.pid")
	d.args = []string{testBinary(t), "-test.run=TestHelperProcess"}
	t.Setenv(helperEnv, "1")
	t.Setenv(helperModeEnv, "sleep")

	oldTimeout := daemonStartTimeout
	daemonStartTimeout = 100 * time.Millisecond
	t.Cleanup(func() { daemonStartTimeout = oldTimeout })

	if err := d.doRun(); err != nil {
		t.Fatalf("doRun error: %v", err)
	}
	cmd := d.getCmd()
	err := d.waitDaemonStarted()
	if err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("waitDaemonStarted err = %v, want timeout", err)
	}
	if isProcessAlive(cmd.Process.Pid) {
		t.Fatalf("timed out child[%d] still alive", cmd.Process.Pid)
	}
}

func TestCommandsMissingPidFileNotRunning(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	for _, command := range []string{"reload", "stop", "kill"} {
		d := newTestDaemon("test-cmd-missing", filepath.Join(t.TempDir(), "missing.pid"))
		var err error
		switch command {
		case "reload":
			err = d._reload()
		case "stop":
			err = d._stop()
		case "kill":
			err = d._kill()
		}
		if err == nil || !strings.Contains(err.Error(), "not running") {
			t.Fatalf("%s missing pid err = %v, want not running", command, err)
		}
	}
}

func TestCommandsStalePidFileCleanup(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	dead := deadPid(t)
	for _, command := range []string{"reload", "stop", "kill"} {
		pidFile := filepath.Join(t.TempDir(), "app.pid")
		if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-%d", dead, dead)), 0o644); err != nil {
			t.Fatal(err)
		}
		d := newTestDaemon("test-cmd-stale", pidFile)
		var err error
		switch command {
		case "reload":
			err = d._reload()
		case "stop":
			err = d._stop()
		case "kill":
			err = d._kill()
		}
		if err == nil || !strings.Contains(err.Error(), "not running") {
			t.Fatalf("%s stale pid err = %v, want not running", command, err)
		}
		if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("%s stale pid file not cleaned: %v", command, statErr)
		}
	}
}

func TestCommandsCorruptPidFileCleanup(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := os.WriteFile(pidFile, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := newTestDaemon("test-cmd-corrupt", pidFile)
	err := d._reload()
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("_reload corrupt err = %v, want not running", err)
	}
	if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("corrupt pid file not cleaned: %v", statErr)
	}
}

func TestKillWorkerProcessGroup(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	dead := deadPid(t)
	helper := startHelper(t, "sleep", true)
	helper.waitReady(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-%d", dead, helper.pid)), 0o644); err != nil {
		t.Fatal(err)
	}

	d := newTestDaemon("test-kill-worker", pidFile)
	if err := d._kill(); err != nil {
		t.Fatalf("_kill error: %v", err)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after kill: %v", err)
	}
	_ = helper.wait(t, 2*time.Second)
	if isProcessAlive(helper.pid) {
		t.Fatal("worker still alive after _kill")
	}
}

func TestStopTimeoutKillsWorkerGroup(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	dead := deadPid(t)
	helper := startHelper(t, "ignore-term", true)
	helper.waitReady(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-%d", dead, helper.pid)), 0o644); err != nil {
		t.Fatal(err)
	}

	oldTimeout := daemonStopTimeout
	daemonStopTimeout = 150 * time.Millisecond
	t.Cleanup(func() { daemonStopTimeout = oldTimeout })

	d := newTestDaemon("test-stop-timeout", pidFile)
	start := time.Now()
	if err := d._stop(); err != nil {
		t.Fatalf("_stop error: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("_stop returned before timeout: %s", elapsed)
	}
	_ = helper.wait(t, 2*time.Second)
	if isProcessAlive(helper.pid) {
		t.Fatal("worker still alive after stop timeout")
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not cleaned after stop timeout: %v", err)
	}
}

func TestStopAndReloadLiveProcess(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	mark := filepath.Join(t.TempDir(), "reload.mark")
	helper := startHelper(t, "usr1", true, helperMarkEnv+"="+mark)
	helper.waitReady(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-0", helper.pid)), 0o644); err != nil {
		t.Fatal(err)
	}

	d := newTestDaemon("test-reload-live", pidFile)
	if err := d._reload(); err != nil {
		t.Fatalf("_reload error: %v", err)
	}
	waitForFile(t, mark, 2*time.Second)

	if err := d._stop(); err != nil {
		t.Fatalf("_stop error: %v", err)
	}
	_ = helper.wait(t, 2*time.Second)
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not cleaned after stop: %v", err)
	}
}

type blockingServ struct {
	testServ
	started chan struct{}
	stopped chan struct{}
}

func (s *blockingServ) Run(a AppInterface) error {
	close(s.started)
	<-a.Context().Done()
	close(s.stopped)
	return nil
}

func (s *blockingServ) AsyncLog(AppInterface) {}

type reloadServ struct {
	testServ
	reloads int32
}

func (s *reloadServ) Reload(AppInterface) error {
	atomic.AddInt32(&s.reloads, 1)
	return nil
}

func TestRunAppCancelGraceful(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	d := NewDaemon("test-runapp")
	serv := &blockingServ{started: make(chan struct{}), stopped: make(chan struct{})}
	d.serv = serv

	done := make(chan error, 1)
	go func() { done <- d.runApp() }()

	select {
	case <-serv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("service did not start")
	}

	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runApp error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runApp did not return after cancel")
	}

	select {
	case <-serv.stopped:
	default:
		t.Fatal("service did not observe context cancel")
	}
}

func TestHandleWorkerSignal(t *testing.T) {
	d := NewDaemon("test-worker-signal")
	serv := &reloadServ{}
	d.serv = serv

	if d.handleWorkerSignal(syscall.SIGUSR1) {
		t.Fatal("SIGUSR1 should not terminate")
	}
	if atomic.LoadInt32(&serv.reloads) != 1 {
		t.Fatalf("reload count = %d, want 1", serv.reloads)
	}
	if d.handleWorkerSignal(syscall.SIGUSR2) {
		t.Fatal("SIGUSR2 should not terminate")
	}
	if atomic.LoadInt32(&serv.reloads) != 1 {
		t.Fatalf("SIGUSR2 changed reload count: %d", serv.reloads)
	}
	if d.handleWorkerSignal(syscall.SIGHUP) {
		t.Fatal("SIGHUP should not terminate")
	}
	if !d.handleWorkerSignal(syscall.SIGTERM) {
		t.Fatal("SIGTERM should terminate")
	}
	if d.Context().Err() == nil {
		t.Fatal("context should be canceled after SIGTERM")
	}

	d2 := NewDaemon("test-worker-signal-int")
	if !d2.handleWorkerSignal(os.Interrupt) {
		t.Fatal("SIGINT should terminate")
	}
}

func TestRunChildCancel(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	ctx, cancel := context.WithCancel(context.Background())
	d := &Daemon{name: "test-child", ctx: ctx, cancel: cancel, sig: make(chan os.Signal, 1)}
	backoff := 5 * time.Second
	var calls int32

	d.wait.Add(1)
	go func() {
		defer d.wait.Done()
		_ = d.invokeWithBackoff(&backoff, 60*time.Second, func(a AppInterface) {
			atomic.AddInt32(&calls, 1)
			panic("boom")
		})
	}()

	deadline := time.Now().Add(time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()

	done := make(chan struct{})
	go func() {
		d.wait.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("invokeWithBackoff did not return after cancel")
	}

	if backoff != 10*time.Second {
		t.Fatalf("backoff = %s, want 10s", backoff)
	}
}

func TestRunChildLoopCancel(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	d := NewDaemon("test-runchild")
	d.RunChild(func(a AppInterface) { panic("loop") })
	time.Sleep(50 * time.Millisecond)
	d.term()

	done := make(chan struct{})
	go func() {
		d.wait.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunChild loop did not stop after cancel")
	}
}
