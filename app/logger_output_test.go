package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureLogger struct {
	mu      sync.Mutex
	entries []string
}

func (l *captureLogger) add(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, level+": "+fmt.Sprintf(format, args...))
}

func (l *captureLogger) Info(format string, args ...any) {
	l.add("info", format, args...)
}

func (l *captureLogger) Warn(format string, args ...any) {
	l.add("warn", format, args...)
}

func (l *captureLogger) Error(format string, args ...any) {
	l.add("error", format, args...)
}

func (l *captureLogger) contains(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.entries {
		if strings.Contains(e, sub) {
			return true
		}
	}

	return false
}

func (l *captureLogger) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

func TestWithLoggerCapturesStartFailure(t *testing.T) {
	fakeArgsNoGoRun(t)
	log := &captureLogger{}
	out := &bytes.Buffer{}
	app := New("cap-start", WithLogger(log), WithOutput(out))
	app.SetServ(&testServ{})
	pidFile := filepath.Join(t.TempDir(), "app.run.pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-0", os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	app.pidFile = pidFile

	if err := app.startDaemon(); err == nil {
		t.Fatal("startDaemon should fail when app is already running")
	}
	if !log.contains("cap-start") || !log.contains("is running") {
		t.Fatalf("logger did not capture start failure: %v", log.entries)
	}
	if !strings.Contains(out.String(), "cap-start") || !strings.Contains(out.String(), "started") {
		t.Fatalf("output writer did not capture failure: %q", out.String())
	}
}

func TestWithLoggerCapturesReloadNoPid(t *testing.T) {
	log := &captureLogger{}
	out := &bytes.Buffer{}
	app := New("cap-reload", WithLogger(log), WithOutput(out))
	app.SetServ(&testServ{})
	app.pidFile = filepath.Join(t.TempDir(), "missing.pid")

	if err := app._reload(); err == nil {
		t.Fatal("_reload should fail without pid file")
	}
	if !log.contains("cap-reload") || !log.contains("not running") {
		t.Fatalf("logger did not capture notRunning: %v", log.entries)
	}
	if !strings.Contains(out.String(), "cap-reload") || !strings.Contains(out.String(), "reloaded") {
		t.Fatalf("output writer did not capture notRunning output: %q", out.String())
	}
}

func TestWithLoggerCapturesInitError(t *testing.T) {
	log := &captureLogger{}
	app := New("cap-init", WithLogger(log), WithOutput(&bytes.Buffer{}))
	app.serv = &healthServ{initErr: errors.New("init boom")}
	err := app.runApp()
	if !errors.Is(err, Err_App_Init) {
		t.Fatalf("runApp error = %v, want Err_App_Init", err)
	}
	if !log.contains("cap-init") || !log.contains("init error") || !log.contains("init boom") {
		t.Fatalf("logger did not capture init error: %v", log.entries)
	}
}

func TestOutputIsolationBetweenApps(t *testing.T) {
	outA := &bytes.Buffer{}
	outB := &bytes.Buffer{}
	a := New("iso-a", WithOutput(outA))
	b := New("iso-b", WithOutput(outB))
	a.SetServ(&testServ{})
	b.SetServ(&testServ{})
	a.pidFile = filepath.Join(t.TempDir(), "a.pid")
	b.pidFile = filepath.Join(t.TempDir(), "b.pid")
	resetDebugForTest(t, &bytes.Buffer{})

	if err := a._reload(); err == nil {
		t.Fatal("a _reload should fail")
	}
	if err := b._reload(); err == nil {
		t.Fatal("b _reload should fail")
	}
	if !strings.Contains(outA.String(), "iso-a") || strings.Contains(outA.String(), "iso-b") {
		t.Fatalf("outA polluted: %q", outA.String())
	}
	if !strings.Contains(outB.String(), "iso-b") || strings.Contains(outB.String(), "iso-a") {
		t.Fatalf("outB polluted: %q", outB.String())
	}
}

func TestOutputWriterFallbacksAndErrorWriter(t *testing.T) {
	app := NewDaemon("writer-fallback")
	if app.outWriter() != os.Stdout || app.errWriter() != os.Stderr {
		t.Fatal("default writers should fall back to os.Stdout/os.Stderr")
	}

	errBuf := &bytes.Buffer{}
	outBuf := &bytes.Buffer{}
	configured := NewDaemonWithOptions("writer-config", WithOutput(outBuf), WithErrorOutput(errBuf))
	if configured.outWriter() != outBuf || configured.errWriter() != errBuf {
		t.Fatal("configured writers not returned")
	}

	zero := NewDaemonWithOptions("writer-zero", WithConfig(Config{}))
	if zero.outWriter() != os.Stdout || zero.errWriter() != os.Stderr {
		t.Fatal("nil writers in Config should fall back to std streams")
	}
}

func TestDefaultLoggerAdapter(t *testing.T) {
	var buf bytes.Buffer
	resetDebugForTest(t, &buf)
	defaultLogger.Info("probe-default-info %d", 1)
	defaultLogger.Warn("probe-default-warn %d", 2)
	defaultLogger.Error("probe-default-error %d", 3)

	out := buf.String()
	for _, want := range []string{"probe-default-info", "probe-default-warn", "probe-default-error"} {
		if !strings.Contains(out, want) {
			t.Fatalf("default logger output missing %q: %q", want, out)
		}
	}

	d := NewDaemon("default-logger-daemon")
	d.logWarn("probe-daemon-warn")
	if !strings.Contains(buf.String(), "probe-daemon-warn") {
		t.Fatalf("daemon logWarn did not use default logger: %q", buf.String())
	}
}

func TestCommandLineOutputAndUsage(t *testing.T) {
	buf := &bytes.Buffer{}
	cl := NewCommandLine()
	cl.SetOutput(buf)
	cl.FlagLong("name", "def", TYPE_STRING, "name flag")

	err := cl.ParseE([]string{"--help"})
	if !errors.Is(err, ErrHelpRequested) {
		t.Fatalf("ParseE help err = %v, want ErrHelpRequested", err)
	}
	if count := strings.Count(buf.String(), "Usage:"); count != 1 {
		t.Fatalf("help printed %d times, want 1: %q", count, buf.String())
	}
	if !strings.Contains(buf.String(), "name flag") {
		t.Fatalf("help output missing flag: %q", buf.String())
	}

	usageBuf := &bytes.Buffer{}
	usageCalls := 0
	cl2 := NewCommandLine()
	cl2.SetOutput(usageBuf)
	cl2.SetUsage(func() {
		usageCalls++
		fmt.Fprint(usageBuf, "CUSTOM-USAGE")
	})
	cl2.FlagLong("name", "def", TYPE_STRING, "name flag")

	if err := cl2.ParseE([]string{"--help"}); !errors.Is(err, ErrHelpRequested) {
		t.Fatalf("custom usage help err = %v", err)
	}
	if usageCalls != 1 || usageBuf.String() != "CUSTOM-USAGE" {
		t.Fatalf("custom usage not used: calls=%d out=%q", usageCalls, usageBuf.String())
	}

	usageCalls = 0
	cl3 := NewCommandLine()
	cl3.SetOutput(usageBuf)
	cl3.SetUsage(func() {
		usageCalls++
		fmt.Fprint(usageBuf, "CUSTOM-USAGE")
	})
	cl3.FlagLong("name", "def", TYPE_STRING, "name flag")
	if err := cl3.ParseE([]string{"--bad"}); err == nil {
		t.Fatal("unknown flag should return error")
	}
	if usageCalls != 1 {
		t.Fatalf("parse error usage calls = %d, want 1", usageCalls)
	}
}

func TestHelpWriterAndCommandHelpTo(t *testing.T) {
	buf := &bytes.Buffer{}
	h := NewHelp("testapp")
	h.Writer = buf
	h.Title = "Test app"
	h.Args.Add("daemon", "run daemon", false, false)
	cmd := h.Commands.AddCommand("create", "create module")
	cmd.AddArg("path", "config path", false, true)
	sub := cmd.AddCommand("config", "config sub")
	sub.AddArg("o", "open", true, false)

	h.Show()
	h.Help("create")
	h.Help("create", "config")
	out := buf.String()
	for _, want := range []string{"Test app", "create module", "config sub", "Usage:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help writer output missing %q: %q", want, out)
		}
	}
}

func TestClockConfigUsed(t *testing.T) {
	now := time.Date(2030, 5, 6, 7, 8, 9, 0, time.UTC)
	d := NewDaemonWithOptions("clock-app", WithClock(fixedClock{now: now}))
	if d.clock().Now().Equal(now) != true {
		t.Fatal("injected clock not used")
	}
}
