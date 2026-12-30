package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseEReturnsErrorWithoutExit(t *testing.T) {
	buf := &bytes.Buffer{}
	cl := NewCommandLine()
	cl.SetOutput(buf)
	cl.FlagLong("name", "def", TYPE_STRING, "name")
	usageCalls := 0
	cl.SetUsage(func() {
		usageCalls++
	})

	err := cl.ParseE([]string{"--unknown"})
	if err == nil {
		t.Fatal("ParseE unknown flag should return error")
	}
	if !strings.Contains(err.Error(), "not defined") {
		t.Fatalf("ParseE error = %q, want original text", err.Error())
	}
	if errors.Is(err, ErrHelpRequested) {
		t.Fatal("parse error must not be ErrHelpRequested")
	}
	if usageCalls != 1 {
		t.Fatalf("usage calls = %d, want 1", usageCalls)
	}

	cl2 := NewCommandLine()
	cl2.FlagLong("name", "def", TYPE_STRING, "name")
	if err := cl2.Parse([]string{"--name"}); err == nil {
		t.Fatal("Parse should return error for missing value")
	} else if !strings.Contains(err.Error(), "has value") {
		t.Fatalf("Parse error = %q, want has value", err.Error())
	}
}

func TestParseHelpReturnsErrHelpRequested(t *testing.T) {
	cases := [][]string{{"-h"}, {"--help"}, {"-help"}}
	for _, args := range cases {
		buf := &bytes.Buffer{}
		cl := NewCommandLine()
		cl.SetOutput(buf)
		cl.FlagLong("name", "def", TYPE_STRING, "name flag")
		err := cl.ParseE(args)
		if !errors.Is(err, ErrHelpRequested) {
			t.Fatalf("ParseE(%v) err = %v, want ErrHelpRequested", args, err)
		}
		if count := strings.Count(buf.String(), "Usage:"); count != 1 {
			t.Fatalf("ParseE(%v) printed usage %d times: %q", args, count, buf.String())
		}
	}

	cl := NewCommandLine()
	cl.SetOutput(&bytes.Buffer{})
	cl.args = []string{"--help"}
	if _, err := cl.parseOne(); !errors.Is(err, ErrHelpRequested) {
		t.Fatalf("parseOne help err = %v, want ErrHelpRequested", err)
	}
}

func TestRunContextUnknownArgReturnsError(t *testing.T) {
	out := &bytes.Buffer{}
	app := New("runctx-error", WithOutput(out))
	app.SetServ(&testServ{})
	resetDebugForTest(t, &bytes.Buffer{})

	err := app.RunContext(context.Background(), []string{"--unknown"})
	if err == nil {
		t.Fatal("RunContext unknown arg should return error")
	}
	if !strings.Contains(err.Error(), "not defined") {
		t.Fatalf("RunContext error = %q", err.Error())
	}
	if !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("RunContext error should print usage to output: %q", out.String())
	}
}

func TestRunContextHelpReturnsNilAndPrintsHelp(t *testing.T) {
	out := &bytes.Buffer{}
	app := New("runctx-help", WithOutput(out))
	app.SetServ(&testServ{})
	resetDebugForTest(t, &bytes.Buffer{})

	if err := app.RunContext(context.Background(), []string{"--help"}); err != nil {
		t.Fatalf("RunContext help error: %v", err)
	}
	if !strings.Contains(out.String(), "command line of runctx-help") {
		t.Fatalf("RunContext help output missing app help: %q", out.String())
	}
	if strings.Count(out.String(), "Usage:") != 1 {
		t.Fatalf("RunContext help printed usage wrong count: %q", out.String())
	}
}

func TestRunContextHelpCommandReturnsNil(t *testing.T) {
	out := &bytes.Buffer{}
	app := New("runctx-help-cmd", WithOutput(out))
	app.SetServ(&testServ{})
	resetDebugForTest(t, &bytes.Buffer{})

	if err := app.RunContext(context.Background(), []string{"help"}); err != nil {
		t.Fatalf("RunContext help command error: %v", err)
	}
	if !strings.Contains(out.String(), "command line of runctx-help-cmd") {
		t.Fatalf("RunContext help command output missing help: %q", out.String())
	}
	if strings.Count(out.String(), "Usage:") != 1 {
		t.Fatalf("RunContext help command printed usage wrong count: %q", out.String())
	}
}

func TestRunContextVersionOutput(t *testing.T) {
	t.Setenv(Ko_Cli_Daemon_Background, "")
	out := &bytes.Buffer{}
	app := New("runctx-version", WithOutput(out))
	app.SetServ(&testServ{})
	resetDebugForTest(t, &bytes.Buffer{})

	if err := app.RunContext(context.Background(), []string{"--version"}); err != nil {
		t.Fatalf("RunContext version error: %v", err)
	}
	for _, want := range []string{"App Name", "runctx-version", "Version", "0.0.0", "kovey"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("version output missing %q: %q", want, out.String())
		}
	}
}

func TestRunContextCanceledContext(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	app := New("runctx-canceled", WithOutput(&bytes.Buffer{}))
	serv := &healthServ{block: true}
	app.serv = serv
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() { done <- app.RunContext(ctx, []string{"start"}) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunContext with canceled context did not return")
	}
}

type customUsageServ struct {
	*testServ
	called *int
}

func (s *customUsageServ) Usage() {
	*s.called++
}

func TestSetServDefaultAndCustomUsage(t *testing.T) {
	out := &bytes.Buffer{}
	app := New("usage-default", WithOutput(out))
	app.SetServ(&testServ{})
	app.getCmdLine().printUsage()
	if !strings.Contains(out.String(), "command line of usage-default") {
		t.Fatalf("default ServBase usage should use instance command line: %q", out.String())
	}

	called := 0
	custom := &customUsageServ{testServ: &testServ{}, called: &called}
	app2 := New("usage-custom", WithOutput(&bytes.Buffer{}))
	app2.SetServ(custom)
	app2.getCmdLine().printUsage()
	if called != 1 {
		t.Fatalf("custom Usage calls = %d, want 1", called)
	}
}

type flagErrServ struct {
	*testServ
}

func (s *flagErrServ) Flag(AppInterface) error {
	return errors.New("flag boom")
}

func TestRunContextFlagError(t *testing.T) {
	app := New("runctx-flag-err", WithOutput(&bytes.Buffer{}))
	app.serv = &flagErrServ{testServ: &testServ{}}
	err := app.RunContext(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "flag boom") {
		t.Fatalf("RunContext flag error = %v", err)
	}
}

func TestLibrarySourceHasNoOsExit(t *testing.T) {
	dirs := []string{".", "../gui", "../env", "../util"}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			if strings.Contains(string(data), "os.Exit") {
				t.Fatalf("library file %s must not call os.Exit", path)
			}
		}
	}
}

func TestDaemonRunCommandStartAndRestartLegacy(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	for _, command := range []string{Ko_Command_Start, Ko_Command_Restart} {
		app := NewApp("cmd-" + command)
		app.SetServ(&testServ{})
		if err := app._runCommand(command); err != nil {
			t.Fatalf("%s error: %v", command, err)
		}
	}
}

func TestServUsageByteCheck(t *testing.T) {
	if !isDefaultServUsage(&testServ{}) {
		t.Fatal("testServ embedded ServBase.Usage should be detected as default")
	}
	if isDefaultServUsage(&bareServ{}) {
		t.Fatal("bareServ explicit Usage should not be detected as default")
	}
	called := 0
	custom := &customUsageServ{testServ: &testServ{}, called: &called}
	if isDefaultServUsage(custom) {
		t.Fatal("customUsageServ override should not be detected as default")
	}
}

func TestParseErrorWrapsOriginal(t *testing.T) {
	out := &bytes.Buffer{}
	cl := NewCommandLine()
	cl.SetOutput(out)
	err := cl.ParseE([]string{"--name"})
	if err == nil || !strings.Contains(fmt.Sprint(err), "not defined") {
		t.Fatalf("ParseE error = %v", err)
	}
}
