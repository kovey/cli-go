package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kovey/cli-go/env"
	"github.com/kovey/debug-go/debug"
)

func resetDebugForTest(t *testing.T, w *bytes.Buffer) {
	t.Helper()
	debug.SetWriter(w)
	t.Cleanup(func() {
		debug.SetWriter(os.Stdout)
		debug.SetFileLine(debug.File_Line_Off)
		debug.SetLevel(debug.Debug_Info)
	})
}

func TestApplyDebugEnvKeepsProgrammaticLevel(t *testing.T) {
	var buf bytes.Buffer
	resetDebugForTest(t, &buf)
	debug.SetLevel(debug.Debug_Info)
	t.Setenv(env.DEBUG_LEVEL, "")
	t.Setenv(env.DEBUG_SHOW_FILE, "")

	applyDebugEnv()
	debug.Info("probe-level")

	if !strings.Contains(buf.String(), "probe-level") {
		t.Fatalf("debug level was suppressed, output: %q", buf.String())
	}
}

func TestApplyDebugEnvAppliesFileLine(t *testing.T) {
	var buf bytes.Buffer
	resetDebugForTest(t, &buf)
	debug.SetLevel(debug.Debug_Info)
	debug.SetFileLine(debug.File_Line_Off)
	t.Setenv(env.DEBUG_LEVEL, "info")
	t.Setenv(env.DEBUG_SHOW_FILE, "1")

	applyDebugEnv()
	debug.Info("probe-file")

	out := buf.String()
	if !strings.Contains(out, "): probe-file") {
		t.Fatalf("file line output not enabled, output: %q", out)
	}
}

func TestCommandsAddArg(t *testing.T) {
	h := NewHelp("test")
	h.Commands.AddCommand("create", "create module")
	h.Commands.AddArg("create", "path", "config path", false, true)
	h.Commands.AddArg("create", "type", "config type", false, false)

	cmd := h.Get("create")
	if cmd == nil {
		t.Fatal("expected create command")
	}

	required := cmd.args.args["path"]
	if required == nil {
		t.Fatal("expected path arg")
	}
	if required.Comment != "config path" {
		t.Errorf("required comment = %q, want config path", required.Comment)
	}
	if !required.IsRequired || required.Default != "" {
		t.Errorf("required arg state wrong: required=%v default=%q", required.IsRequired, required.Default)
	}

	optional := cmd.args.args["type"]
	if optional == nil {
		t.Fatal("expected type arg")
	}
	if optional.Comment != "config type" {
		t.Errorf("optional comment = %q, want config type", optional.Comment)
	}
	if optional.IsRequired || optional.Default != "" {
		t.Errorf("optional arg state wrong: required=%v default=%q", optional.IsRequired, optional.Default)
	}
}

func TestArgFormatPreservesCommentComma(t *testing.T) {
	withDefault := &Arg{Name: "v", Comment: "use,", Default: "x", IsShort: true}
	got := withDefault.Format("    ", "  ")
	if !strings.Contains(got, "use,default: x") {
		t.Errorf("format with default = %q, want single comma between comment and default", got)
	}
	if strings.Contains(got, "use,,") {
		t.Errorf("format with default = %q, contains duplicated comma", got)
	}

	withoutDefault := &Arg{Name: "daemon", Comment: "use,", IsShort: false}
	got = withoutDefault.Format("    ", "  ")
	if !strings.Contains(got, "use,") {
		t.Errorf("format without default = %q, trailing comma was trimmed", got)
	}
	if !strings.Contains(got, "--daemon") {
		t.Errorf("format without default = %q, missing --daemon", got)
	}
}

func TestArgsAddClearsDefault(t *testing.T) {
	a := NewArgs()
	a.Add("opt", "old", false, "x")
	a.Add("opt", "new", false, nil)

	arg := a.args["opt"]
	if arg.Default != "" {
		t.Errorf("default = %q, want empty after re-add with nil", arg.Default)
	}
	if !arg.IsRequired {
		t.Error("expected arg to be required after re-add with nil")
	}
	if arg.Comment != "new" {
		t.Errorf("comment = %q, want new", arg.Comment)
	}
}

func TestCleanDefaultsResetsParseState(t *testing.T) {
	cl := NewCommandLine()
	cl.Flag("v", "default", TYPE_STRING, "verbose")
	cl.Parse([]string{"-v", "first"})

	cl.CleanDefaults()
	if cl.isParsed || cl.hasFlag || len(cl.args) != 0 || len(cl.others) != 0 {
		t.Fatalf("parse state not cleared: parsed=%v hasFlag=%v args=%v others=%v", cl.isParsed, cl.hasFlag, cl.args, cl.others)
	}

	cl.Flag("v", "default", TYPE_STRING, "verbose")
	cl.Parse([]string{"-v", "second"})
	flag := cl.Get("v")
	if flag == nil || !flag.IsInput() {
		t.Fatal("expected flag to be parsed after CleanDefaults")
	}
	if flag.String() != "second" {
		t.Errorf("flag value = %q, want second", flag.String())
	}
}

func TestArgNegativeIndex(t *testing.T) {
	cl := NewCommandLine()
	cl.FlagArg("create", "create command", 0)
	cl.Parse([]string{"create"})

	if cl.Arg(-1) != nil {
		t.Error("Arg(-1) should return nil")
	}
}

func TestCheckLongRejectsLeadingHyphen(t *testing.T) {
	cl := NewCommandLine()
	for _, name := range []string{"-bad", "-a", "a-"} {
		if err := cl.checkLong(name); err == nil {
			t.Errorf("checkLong(%q) should return error", name)
		}
	}
	if err := cl.checkLong("config-path"); err != nil {
		t.Errorf("checkLong(config-path) should be valid, got %v", err)
	}
}

func TestDaemonStartPrecheckGoRun(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{filepath.Join(os.TempDir(), "go-build-fake", "cli")}
	t.Cleanup(func() { os.Args = oldArgs })

	err := daemonStartPrecheck("app", "")
	if err == nil {
		t.Fatal("expected error when running under temp go-run path")
	}
}

func TestDaemonStartPrecheckRunning(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{"/usr/bin/cli"}
	t.Cleanup(func() { os.Args = oldArgs })

	pidFile := filepath.Join(t.TempDir(), "app.run.pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-0", os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}

	err := daemonStartPrecheck("app", pidFile)
	if err == nil || !strings.Contains(err.Error(), "is running") {
		t.Fatalf("err = %v, want app is running", err)
	}
}

func TestStartDaemonReturnsError(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{"/usr/bin/cli"}
	t.Cleanup(func() { os.Args = oldArgs })

	app := NewApp("test-start-error")
	app.SetServ(&testServ{})
	pidFile := filepath.Join(t.TempDir(), "app.run.pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d-0", os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	app.pidFile = pidFile

	if err := app.startDaemon(); err == nil {
		t.Fatal("startDaemon should return error when pid file exists")
	}
}
