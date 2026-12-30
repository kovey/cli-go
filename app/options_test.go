package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fixedClock struct {
	now time.Time
}

func (c fixedClock) Now() time.Time {
	return c.now
}

func TestDefaultConfigValues(t *testing.T) {
	cfg := DefaultConfig()
	d := cfg.Daemon
	if d.StartTimeout != 10*time.Second || d.StartPollInterval != 100*time.Millisecond {
		t.Fatalf("start config mismatch: %+v", d)
	}
	if d.StopTimeout != 30*time.Second || d.ShutdownTimeout != 25*time.Second {
		t.Fatalf("stop config mismatch: %+v", d)
	}
	if d.RestartInitial != time.Second || d.RestartMax != 30*time.Second || d.RestartJitter != 0 {
		t.Fatalf("restart config mismatch: %+v", d)
	}
	if d.HealthyUptime != 60*time.Second || d.RestartPolicy != RestartAlways {
		t.Fatalf("healthy policy mismatch: %+v", d)
	}
	if d.RestartMaxCount != 0 || d.RestartWindow != 0 {
		t.Fatalf("restart window mismatch: %+v", d)
	}
	if d.HealthCheckInterval != 5*time.Second || d.HealthFailureThreshold != 3 {
		t.Fatalf("health config mismatch: %+v", d)
	}
	if d.ParentPollInterval != time.Second || d.EnvReloadInterval != time.Second {
		t.Fatalf("poll config mismatch: %+v", d)
	}
	if d.HeartbeatInterval != time.Second || d.HeartbeatTimeout != 5*time.Second {
		t.Fatalf("heartbeat config mismatch: %+v", d)
	}
	if cfg.Output != os.Stdout || cfg.ErrorOutput != os.Stderr {
		t.Fatal("default output writers mismatch")
	}
	if cfg.EnvFile != ".env" || cfg.Logger != nil || cfg.Clock == nil {
		t.Fatalf("default config fields mismatch: %+v", cfg)
	}
	if cfg.Clock.Now().IsZero() {
		t.Fatal("real clock should return current time")
	}
}

func TestOptionsApplyToConfig(t *testing.T) {
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	cfg := DefaultConfig()
	cfg.Daemon.StartTimeout = 123 * time.Millisecond
	cfg.Daemon.HealthFailureThreshold = 7
	cfg.Logger = &captureLogger{}
	cfg.Output = &bytes.Buffer{}
	cfg.ErrorOutput = &bytes.Buffer{}
	cfg.EnvFile = "custom.env"
	cfg.Clock = fixedClock{now: now}

	d := NewDaemonWithOptions("opt-app", WithConfig(cfg))
	if d.legacy {
		t.Fatal("NewDaemonWithOptions must not mark legacy")
	}
	if d.cfg.Daemon != cfg.Daemon || d.cfg.Logger != cfg.Logger {
		t.Fatalf("config not applied: %+v", d.cfg)
	}
	if d.cfg.Output != cfg.Output || d.cfg.ErrorOutput != cfg.ErrorOutput {
		t.Fatal("output writers not applied")
	}
	if d.cfg.EnvFile != "custom.env" || d.cfg.Clock != cfg.Clock {
		t.Fatal("env/clock options not applied")
	}
	if d.startTimeout() != 123*time.Millisecond {
		t.Fatalf("startTimeout = %s", d.startTimeout())
	}
	if d.clock().Now() != now {
		t.Fatal("clock option not honored")
	}

	d2 := NewDaemonWithOptions("opt-app2",
		WithDaemonConfig(DaemonConfig{StartTimeout: 55 * time.Millisecond, StartPollInterval: 7 * time.Millisecond}),
		WithOutput(&bytes.Buffer{}),
		WithErrorOutput(&bytes.Buffer{}),
		WithLogger(&captureLogger{}),
		WithEnvFile("other.env"),
		WithClock(fixedClock{now: now}),
	)
	if d2.startTimeout() != 55*time.Millisecond || d2.startPollInterval() != 7*time.Millisecond {
		t.Fatalf("WithDaemonConfig not applied: %+v", d2.cfg.Daemon)
	}
	if d2.cfg.EnvFile != "other.env" || d2.cfg.Logger == nil || d2.cfg.Clock == nil {
		t.Fatalf("options not applied: %+v", d2.cfg)
	}

	d3 := NewDaemonWithOptions("opt-app3", WithEnvFile("x.env"), WithoutEnv())
	if d3.cfg.EnvFile != "" {
		t.Fatalf("WithoutEnv EnvFile = %q, want empty", d3.cfg.EnvFile)
	}
}

func TestLegacyNewDaemonUsesZeroConfigAndFallsBack(t *testing.T) {
	oldStart := daemonStartTimeout
	daemonStartTimeout = 42 * time.Millisecond
	t.Cleanup(func() {
		daemonStartTimeout = oldStart
	})

	legacy := NewDaemon("legacy-app")
	if !legacy.legacy || legacy.cfg.Daemon != (DaemonConfig{}) || legacy.cfg.EnvFile != ".env" {
		t.Fatalf("legacy NewDaemon config = %+v legacy=%v", legacy.cfg, legacy.legacy)
	}
	if legacy.startTimeout() != 42*time.Millisecond || legacy.startPollInterval() != daemonStartTicker {
		t.Fatalf("legacy fallback failed: %s/%s", legacy.startTimeout(), legacy.startPollInterval())
	}

	modern := NewDaemonWithOptions("modern-app")
	if modern.legacy {
		t.Fatal("NewDaemonWithOptions should not be legacy")
	}
	if modern.startTimeout() != 10*time.Second {
		t.Fatalf("default config startTimeout = %s, want 10s", modern.startTimeout())
	}
}

func TestDaemonAccessorConfigAndFallback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Daemon.StopTimeout = 11 * time.Millisecond
	cfg.Daemon.ShutdownTimeout = 12 * time.Millisecond
	cfg.Daemon.HealthCheckInterval = 13 * time.Millisecond
	cfg.Daemon.HealthFailureThreshold = 4
	cfg.Daemon.ParentPollInterval = 14 * time.Millisecond
	cfg.Daemon.EnvReloadInterval = 15 * time.Millisecond

	d := NewDaemonWithOptions("accessor-app", WithConfig(cfg))
	if d.stopTimeout() != 11*time.Millisecond || d.shutdownTimeout() != 12*time.Millisecond {
		t.Fatal("stop/shutdown accessor mismatch")
	}
	if d.healthCheckInterval() != 13*time.Millisecond || d.healthFailureThreshold() != 4 {
		t.Fatal("health accessor mismatch")
	}
	if d.parentPollInterval() != 14*time.Millisecond || d.envReloadInterval() != 15*time.Millisecond {
		t.Fatal("poll accessor mismatch")
	}

	legacy := NewDaemon("accessor-legacy")
	if legacy.clock() == nil {
		t.Fatal("legacy clock fallback is nil")
	}
}

func TestMultiInstanceIsolation(t *testing.T) {
	bufA := &bytes.Buffer{}
	bufB := &bytes.Buffer{}
	a := New("app-a", WithOutput(bufA))
	b := New("app-b", WithOutput(bufB))

	a.FlagLong("mode", "a-mode", TYPE_STRING, "mode for a")
	b.FlagLong("mode", "b-mode", TYPE_STRING, "mode for b")

	fa, err := a.Get("mode")
	if err != nil || fa.String() != "a-mode" {
		t.Fatalf("app-a mode = %v err=%v", fa, err)
	}
	fb, err := b.Get("mode")
	if err != nil || fb.String() != "b-mode" {
		t.Fatalf("app-b mode = %v err=%v", fb, err)
	}

	if err := a.getCmdLine().ParseE([]string{"--mode=override"}); err != nil {
		t.Fatalf("app-a parse error: %v", err)
	}
	if fa.String() != "override" || fb.String() != "b-mode" {
		t.Fatalf("parse leaked across instances: a=%q b=%q", fa.String(), fb.String())
	}

	a.getCmdLine().PrintDefaults()
	b.getCmdLine().PrintDefaults()
	if !strings.Contains(bufA.String(), "command line of app-a") || strings.Contains(bufA.String(), "app-b") {
		t.Fatalf("app-a help output polluted: %q", bufA.String())
	}
	if !strings.Contains(bufB.String(), "command line of app-b") || strings.Contains(bufB.String(), "app-a") {
		t.Fatalf("app-b help output polluted: %q", bufB.String())
	}
	if commandLine.Get("mode") != nil {
		t.Fatal("global command line was polluted by instance flags")
	}
	if GetHelp().AppName == "app-a" || GetHelp().AppName == "app-b" {
		t.Fatalf("global help app name polluted: %q", GetHelp().AppName)
	}
}

func TestNewAndNewAppLegacyDifference(t *testing.T) {
	legacy := NewApp("legacy-new")
	if !legacy.legacy || legacy.cfg.Daemon != (DaemonConfig{}) {
		t.Fatalf("NewApp should use legacy zero config: %+v", legacy.cfg)
	}
	modern := New("modern-new")
	if modern.legacy || modern.cfg.Daemon.StartTimeout != 10*time.Second {
		t.Fatalf("New should use default config: %+v", modern.cfg)
	}
}

func TestEnvFileOptions(t *testing.T) {
	keyOn := "CLI_GO_OPTIONS_ENV_ON"
	keyOff := "CLI_GO_OPTIONS_ENV_OFF"
	t.Cleanup(func() {
		_ = os.Unsetenv(keyOn)
		_ = os.Unsetenv(keyOff)
	})
	_ = os.Unsetenv(keyOn)
	_ = os.Unsetenv(keyOff)

	dir := t.TempDir()
	onPath := filepath.Join(dir, "on.env")
	if err := os.WriteFile(onPath, []byte(keyOn+"=loaded\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	offPath := filepath.Join(dir, "off.env")
	if err := os.WriteFile(offPath, []byte(keyOff+"=loaded\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	New("env-on", WithEnvFile(onPath))
	if got, ok := os.LookupEnv(keyOn); !ok || got != "loaded" {
		t.Fatalf("WithEnvFile not loaded: %q ok=%v", got, ok)
	}

	New("env-off", WithEnvFile(offPath), WithoutEnv())
	if got, ok := os.LookupEnv(keyOff); ok {
		t.Fatalf("WithoutEnv should skip loading, got %q", got)
	}
}

func TestRestartAccessorsAndLegacyFallback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Daemon.RestartInitial = 11 * time.Millisecond
	cfg.Daemon.RestartMax = 22 * time.Millisecond
	cfg.Daemon.RestartJitter = 0.33
	cfg.Daemon.HealthyUptime = 33 * time.Millisecond
	cfg.Daemon.RestartPolicy = RestartNever
	cfg.Daemon.RestartMaxCount = 7
	cfg.Daemon.RestartWindow = 44 * time.Millisecond

	d := NewDaemonWithOptions("restart-accessor", WithConfig(cfg))
	if d.restartInitial() != 11*time.Millisecond || d.restartMax() != 22*time.Millisecond ||
		d.restartJitter() != 0.33 || d.healthyUptime() != 33*time.Millisecond ||
		d.restartPolicy() != RestartNever || d.restartMaxCount() != 7 ||
		d.restartWindow() != 44*time.Millisecond {
		t.Fatal("configured restart accessors mismatch")
	}

	oldStart := daemonStartTimeout
	oldStop := daemonStopTimeout
	oldHealthInterval := daemonHealthCheckInterval
	oldHealthThreshold := daemonHealthFailureThreshold
	oldParentPoll := workerParentPollInterval
	daemonStartTimeout = 71 * time.Millisecond
	daemonStopTimeout = 72 * time.Millisecond
	daemonHealthCheckInterval = 73 * time.Millisecond
	daemonHealthFailureThreshold = 6
	workerParentPollInterval = 74 * time.Millisecond
	t.Cleanup(func() {
		daemonStartTimeout = oldStart
		daemonStopTimeout = oldStop
		daemonHealthCheckInterval = oldHealthInterval
		daemonHealthFailureThreshold = oldHealthThreshold
		workerParentPollInterval = oldParentPoll
	})

	legacy := NewDaemon("legacy-restart-accessor")
	if legacy.startTimeout() != 71*time.Millisecond || legacy.stopTimeout() != 72*time.Millisecond ||
		legacy.healthCheckInterval() != 73*time.Millisecond || legacy.healthFailureThreshold() != 6 ||
		legacy.parentPollInterval() != 74*time.Millisecond {
		t.Fatal("legacy duration accessors did not fall back to package vars")
	}
	if legacy.shutdownTimeout() != defaultShutdownTimeout ||
		legacy.restartInitial() != defaultRestartInitial || legacy.restartMax() != defaultRestartMax ||
		legacy.restartJitter() != 0 || legacy.healthyUptime() != defaultHealthyUptime ||
		legacy.restartPolicy() != RestartAlways || legacy.restartMaxCount() != 0 ||
		legacy.restartWindow() != 0 || legacy.envReloadInterval() != time.Second {
		t.Fatal("legacy restart accessors did not fall back to defaults")
	}

	var nilDaemon *Daemon
	if nilDaemon.restartJitter() != 0 || nilDaemon.restartPolicy() != RestartAlways ||
		nilDaemon.restartMaxCount() != 0 || nilDaemon.restartWindow() != 0 {
		t.Fatal("nil daemon accessors must return zero defaults")
	}
}

func TestConfigParentPollIntervalWinsOverLegacy(t *testing.T) {
	resetDebugSafeForTest(t)
	var calls int32
	setParentWatchForTest(t, time.Hour, func() int {
		if atomic.AddInt32(&calls, 1) == 1 {
			return 1000
		}
		return 2000
	})

	cfg := DefaultConfig()
	cfg.Daemon.ParentPollInterval = 5 * time.Millisecond
	d := NewDaemonWithOptions("config-parent-poll", WithConfig(cfg))
	d.isBackground = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.watchParent()
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watchParent did not honor configured ParentPollInterval")
	}
	if !errors.Is(d.getChildRunErr(), Err_App_Parent_Exited) {
		t.Fatalf("childRunErr = %v, want Err_App_Parent_Exited", d.getChildRunErr())
	}
}

func TestRestartPolicyString(t *testing.T) {
	cases := map[RestartPolicy]string{
		RestartAlways:    "always",
		RestartOnFailure: "on-failure",
		RestartNever:     "never",
	}
	for policy, want := range cases {
		if got := policy.String(); got != want {
			t.Fatalf("policy %d String = %q, want %q", policy, got, want)
		}
	}
	if got := RestartPolicy(99).String(); !strings.Contains(got, "99") {
		t.Fatalf("unknown policy String = %q", got)
	}
}
