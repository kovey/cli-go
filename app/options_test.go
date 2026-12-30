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

	d := NewDaemon("opt-app", WithConfig(cfg))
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

	d2 := NewDaemon("opt-app2",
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

	d3 := NewDaemon("opt-app3", WithEnvFile("x.env"), WithoutEnv())
	if d3.cfg.EnvFile != "" {
		t.Fatalf("WithoutEnv EnvFile = %q, want empty", d3.cfg.EnvFile)
	}
}

func TestNewDaemonUsesDefaultConfig(t *testing.T) {
	d := NewDaemon("default-app")
	if d.cfg.Daemon != DefaultConfig().Daemon {
		t.Fatalf("NewDaemon config = %+v, want DefaultConfig", d.cfg.Daemon)
	}
	if d.cfg.EnvFile != ".env" {
		t.Fatalf("NewDaemon EnvFile = %q, want .env", d.cfg.EnvFile)
	}
	if d.startTimeout() != defaultStartTimeout || d.startPollInterval() != defaultStartPollInterval {
		t.Fatalf("default accessors mismatch: %s/%s", d.startTimeout(), d.startPollInterval())
	}

	a := New("new-app")
	if a.cfg.Daemon != DefaultConfig().Daemon {
		t.Fatalf("New config = %+v, want DefaultConfig", a.cfg.Daemon)
	}
}

func TestZeroConfigDaemonAccessorDefaults(t *testing.T) {
	d := newDaemon("zero-config", Config{})
	if d.startTimeout() != defaultStartTimeout || d.startPollInterval() != defaultStartPollInterval ||
		d.stopTimeout() != defaultStopTimeout || d.healthCheckInterval() != defaultHealthCheckInterval ||
		d.healthFailureThreshold() != defaultHealthFailureThreshold ||
		d.parentPollInterval() != defaultParentPollInterval ||
		d.envReloadInterval() != defaultEnvReloadInterval {
		t.Fatalf("zero config accessors mismatch: start=%s poll=%s stop=%s health=%s/%d parent=%s env=%s",
			d.startTimeout(), d.startPollInterval(), d.stopTimeout(),
			d.healthCheckInterval(), d.healthFailureThreshold(),
			d.parentPollInterval(), d.envReloadInterval())
	}
}

func TestDaemonAccessorConfigAndDefaults(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Daemon.StartTimeout = 10 * time.Millisecond
	cfg.Daemon.StopTimeout = 11 * time.Millisecond
	cfg.Daemon.ShutdownTimeout = 12 * time.Millisecond
	cfg.Daemon.HealthCheckInterval = 13 * time.Millisecond
	cfg.Daemon.HealthFailureThreshold = 4
	cfg.Daemon.ParentPollInterval = 14 * time.Millisecond
	cfg.Daemon.EnvReloadInterval = 15 * time.Millisecond

	d := NewDaemon("accessor-app", WithConfig(cfg))
	if d.startTimeout() != 10*time.Millisecond || d.stopTimeout() != 11*time.Millisecond ||
		d.shutdownTimeout() != 12*time.Millisecond {
		t.Fatal("start/stop/shutdown accessor mismatch")
	}
	if d.healthCheckInterval() != 13*time.Millisecond || d.healthFailureThreshold() != 4 {
		t.Fatal("health accessor mismatch")
	}
	if d.parentPollInterval() != 14*time.Millisecond || d.envReloadInterval() != 15*time.Millisecond {
		t.Fatal("poll accessor mismatch")
	}

	zero := newDaemon("accessor-zero", Config{})
	if zero.clock() == nil {
		t.Fatal("zero config clock fallback is nil")
	}
	if zero.startTimeout() != defaultStartTimeout || zero.stopTimeout() != defaultStopTimeout {
		t.Fatal("zero config accessors must use constant defaults")
	}
}

func TestMultiInstanceIsolation(t *testing.T) {
	bufA := &bytes.Buffer{}
	bufB := &bytes.Buffer{}
	a := New("app-a", WithOutput(bufA))
	b := New("app-b", WithOutput(bufB))

	a.FlagLong("mode", "a-mode", TypeString, "mode for a")
	b.FlagLong("mode", "b-mode", TypeString, "mode for b")

	fa, err := a.Get("mode")
	if err != nil || fa.String() != "a-mode" {
		t.Fatalf("app-a mode = %v err=%v", fa, err)
	}
	fb, err := b.Get("mode")
	if err != nil || fb.String() != "b-mode" {
		t.Fatalf("app-b mode = %v err=%v", fb, err)
	}

	if err := a.getCmdLine().Parse([]string{"--mode=override"}); err != nil {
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
	if a.getCmdLine() == b.getCmdLine() || a.getCmdLine().help == b.getCmdLine().help {
		t.Fatal("instances must not share command line or help state")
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

func TestRestartAccessorsAndDefaults(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Daemon.RestartInitial = 11 * time.Millisecond
	cfg.Daemon.RestartMax = 22 * time.Millisecond
	cfg.Daemon.RestartJitter = 0.33
	cfg.Daemon.HealthyUptime = 33 * time.Millisecond
	cfg.Daemon.RestartPolicy = RestartNever
	cfg.Daemon.RestartMaxCount = 7
	cfg.Daemon.RestartWindow = 44 * time.Millisecond

	d := NewDaemon("restart-accessor", WithConfig(cfg))
	if d.restartInitial() != 11*time.Millisecond || d.restartMax() != 22*time.Millisecond ||
		d.restartJitter() != 0.33 || d.healthyUptime() != 33*time.Millisecond ||
		d.restartPolicy() != RestartNever || d.restartMaxCount() != 7 ||
		d.restartWindow() != 44*time.Millisecond {
		t.Fatal("configured restart accessors mismatch")
	}

	zero := newDaemon("zero-restart-accessor", Config{})
	if zero.shutdownTimeout() != defaultShutdownTimeout ||
		zero.restartInitial() != defaultRestartInitial || zero.restartMax() != defaultRestartMax ||
		zero.restartJitter() != 0 || zero.healthyUptime() != defaultHealthyUptime ||
		zero.restartPolicy() != RestartAlways || zero.restartMaxCount() != 0 ||
		zero.restartWindow() != 0 || zero.envReloadInterval() != time.Second {
		t.Fatal("zero config restart accessors did not fall back to constants")
	}

	var nilDaemon *Daemon
	if nilDaemon.restartJitter() != 0 || nilDaemon.restartPolicy() != RestartAlways ||
		nilDaemon.restartMaxCount() != 0 || nilDaemon.restartWindow() != 0 {
		t.Fatal("nil daemon accessors must return zero defaults")
	}
}

func TestConfigParentPollInterval(t *testing.T) {
	resetDebugSafeForTest(t)
	var calls int32
	cfg := DefaultConfig()
	cfg.Daemon.ParentPollInterval = 5 * time.Millisecond
	d := NewDaemon("config-parent-poll", WithConfig(cfg))
	d.parentPID = func() int {
		if atomic.AddInt32(&calls, 1) == 1 {
			return 1000
		}
		return 2000
	}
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
	if !errors.Is(d.getChildRunErr(), ErrAppParentExited) {
		t.Fatalf("childRunErr = %v, want ErrAppParentExited", d.getChildRunErr())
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
