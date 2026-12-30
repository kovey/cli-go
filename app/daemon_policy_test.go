package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitSupervisorDone(t *testing.T, done <-chan error, timeout time.Duration) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		t.Fatal("supervisor did not return in time")
		return nil
	}
}

func TestApplyJitterBounds(t *testing.T) {
	base := time.Second
	sup := &daemonSupervisor{restartInitial: base, restartMax: 30 * time.Second}

	sup.restartJitter = 0
	sup.jitterRand = func() float64 { return 1 }
	if got := sup.applyJitter(base); got != base {
		t.Fatalf("zero jitter delay = %s, want %s", got, base)
	}
	if got := sup.restartDelay(0, 0); got != backoffAfterExit(0, 0, sup.healthyUptime, sup.restartInitial, sup.restartMax) {
		t.Fatalf("zero jitter restartDelay = %s, want legacy backoff", got)
	}

	sup.restartJitter = 0.5
	cases := []struct {
		r    float64
		want time.Duration
	}{
		{r: 0, want: 500 * time.Millisecond},
		{r: 0.5, want: time.Second},
		{r: 1, want: 1500 * time.Millisecond},
		{r: -1, want: 500 * time.Millisecond},
		{r: 2, want: 1500 * time.Millisecond},
	}
	for _, tc := range cases {
		r := tc.r
		sup.jitterRand = func() float64 { return r }
		got := sup.applyJitter(base)
		if got != tc.want {
			t.Fatalf("jitter 0.5 r=%v delay = %s, want %s", tc.r, got, tc.want)
		}
		minBound := time.Duration(float64(base) * 0.5)
		maxBound := time.Duration(float64(base) * 1.5)
		if got < minBound || got > maxBound || got > sup.restartMax {
			t.Fatalf("jitter 0.5 r=%v delay %s out of bounds [%s, %s]", tc.r, got, minBound, maxBound)
		}
	}

	sup.restartMax = 1200 * time.Millisecond
	sup.jitterRand = func() float64 { return 1 }
	if got := sup.applyJitter(base); got != 1200*time.Millisecond {
		t.Fatalf("restartMax clamp = %s, want 1200ms", got)
	}
	sup.restartMax = 30 * time.Second
	if got := sup.applyJitter(30 * time.Second); got != 30*time.Second {
		t.Fatalf("restartMax cap on max base = %s, want 30s", got)
	}

	sup.restartJitter = 2
	sup.jitterRand = func() float64 { return 1 }
	if got := sup.applyJitter(base); got != 2*time.Second {
		t.Fatalf("jitter > 1 clamp = %s, want 2s", got)
	}

	sup.restartJitter = 0.5
	sup.jitterRand = func() float64 { return 1 }
	if got := sup.applyJitter(-base); got != -base {
		t.Fatalf("negative delay fallback = %s, want %s", got, -base)
	}

	sup.jitterRand = nil
	got := sup.applyJitter(base)
	if got < 500*time.Millisecond || got > 1500*time.Millisecond {
		t.Fatalf("default rand jitter delay = %s out of bounds", got)
	}
}

func TestRestartPolicyDecision(t *testing.T) {
	errBoom := errors.New("exit status 1")
	cases := []struct {
		name    string
		policy  RestartPolicy
		exitErr error
		pending string
		allowed bool
	}{
		{name: "always failure", policy: RestartAlways, exitErr: errBoom, allowed: true},
		{name: "always clean", policy: RestartAlways, allowed: true},
		{name: "never failure", policy: RestartNever, exitErr: errBoom, allowed: false},
		{name: "never clean", policy: RestartNever, allowed: false},
		{name: "on-failure failure", policy: RestartOnFailure, exitErr: errBoom, allowed: true},
		{name: "on-failure clean", policy: RestartOnFailure, allowed: false},
		{name: "on-failure clean reason", policy: RestartOnFailure, pending: "worker exited cleanly", allowed: false},
		{name: "on-failure pending failure", policy: RestartOnFailure, pending: "worker heartbeat timeout after 5s", allowed: true},
		{name: "unknown policy", policy: RestartPolicy(99), allowed: true},
	}

	for _, tc := range cases {
		sup := &daemonSupervisor{policy: tc.policy, pendingExitReason: tc.pending}
		if got := sup.restartAllowedByPolicy(tc.exitErr); got != tc.allowed {
			t.Fatalf("%s: restartAllowedByPolicy = %v, want %v", tc.name, got, tc.allowed)
		}
	}

	sup := &daemonSupervisor{}
	if err := sup.policyExitErr(nil); err != nil {
		t.Fatalf("policyExitErr(clean) = %v, want nil", err)
	}
	sup.pendingExitReason = "worker heartbeat timeout after 5s"
	if err := sup.policyExitErr(nil); err == nil || !strings.Contains(err.Error(), "heartbeat timeout") {
		t.Fatalf("policyExitErr(pending) = %v, want pending reason error", err)
	}
	sup.pendingExitReason = "db down"
	if err := sup.policyExitErr(errBoom); !errors.Is(err, errBoom) {
		t.Fatalf("policyExitErr(exit) = %v, want exit error", err)
	}
}

func TestAllowRestartWindow(t *testing.T) {
	unlimited := &daemonSupervisor{}
	for i := 0; i < 3; i++ {
		if !unlimited.allowRestartAt(time.Now()) {
			t.Fatal("maxRestarts <= 0 must allow unlimited restarts")
		}
	}
	if len(unlimited.restartTimes) != 0 {
		t.Fatalf("unlimited restarts should not record times: %v", unlimited.restartTimes)
	}

	lifetime := &daemonSupervisor{maxRestarts: 2}
	now := time.Now()
	if !lifetime.allowRestartAt(now) || !lifetime.allowRestartAt(now) {
		t.Fatal("first two restarts within lifetime window must be allowed")
	}
	if lifetime.allowRestartAt(now) || lifetime.allowRestartAt(now.Add(time.Hour)) {
		t.Fatal("restarts beyond maxRestarts without window must be denied")
	}

	sup := &daemonSupervisor{maxRestarts: 2, restartWindow: time.Second}
	t0 := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if !sup.allowRestartAt(t0) || !sup.allowRestartAt(t0.Add(100*time.Millisecond)) {
		t.Fatal("first two restarts in window must be allowed")
	}
	if sup.allowRestartAt(t0.Add(200 * time.Millisecond)) {
		t.Fatal("third restart inside window must be denied")
	}
	if !sup.allowRestartAt(t0.Add(1200 * time.Millisecond)) {
		t.Fatal("restart after older entries expired must be allowed")
	}
	if !sup.allowRestartAt(t0.Add(1300 * time.Millisecond)) {
		t.Fatal("second restart inside slid window must be allowed")
	}
	if sup.allowRestartAt(t0.Add(1400 * time.Millisecond)) {
		t.Fatal("restart over window limit must be denied")
	}
	if !sup.allowRestartAt(t0.Add(2200 * time.Millisecond)) {
		t.Fatal("boundary-expired entry should be pruned from window")
	}

	live := &daemonSupervisor{maxRestarts: 1, restartWindow: time.Second}
	if !live.allowRestart() || live.allowRestart() {
		t.Fatal("allowRestart must enforce maxRestarts with real clock")
	}
}

func TestNewDaemonSupervisorConfigWiring(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Daemon.RestartInitial = 11 * time.Millisecond
	cfg.Daemon.RestartMax = 22 * time.Millisecond
	cfg.Daemon.RestartJitter = 0.25
	cfg.Daemon.HealthyUptime = 33 * time.Millisecond
	cfg.Daemon.ShutdownTimeout = 44 * time.Millisecond
	cfg.Daemon.RestartPolicy = RestartOnFailure
	cfg.Daemon.RestartMaxCount = 5
	cfg.Daemon.RestartWindow = 66 * time.Millisecond

	d := NewDaemonWithOptions("sup-config-wire", WithConfig(cfg))
	sup := newDaemonSupervisor(d)
	if sup.restartInitial != 11*time.Millisecond || sup.restartMax != 22*time.Millisecond ||
		sup.restartJitter != 0.25 || sup.healthyUptime != 33*time.Millisecond ||
		sup.shutdownTimeout != 44*time.Millisecond || sup.policy != RestartOnFailure ||
		sup.maxRestarts != 5 || sup.restartWindow != 66*time.Millisecond {
		t.Fatalf("supervisor config not wired: %+v", sup)
	}

	legacy := NewDaemon("sup-legacy-wire")
	legacySup := newDaemonSupervisor(legacy)
	if legacySup.restartInitial != defaultRestartInitial || legacySup.restartMax != defaultRestartMax ||
		legacySup.restartJitter != 0 || legacySup.healthyUptime != defaultHealthyUptime ||
		legacySup.shutdownTimeout != defaultShutdownTimeout || legacySup.policy != RestartAlways ||
		legacySup.maxRestarts != 0 || legacySup.restartWindow != 0 {
		t.Fatalf("legacy supervisor defaults mismatch: %+v", legacySup)
	}
}

func TestSupervisorRestartPolicyNeverStops(t *testing.T) {
	cases := []struct {
		mode       string
		wantErrSub string
	}{
		{mode: "exit1", wantErrSub: "exit status 1"},
		{mode: "exit0"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			resetDebugSafeForTest(t)
			pidFile := filepath.Join(t.TempDir(), "app.pid")
			d := newSupervisorDaemon(t, pidFile, tc.mode)
			d.cfg.Daemon.RestartPolicy = RestartNever
			sup := newDaemonSupervisor(d)
			sup.shutdownTimeout = 2 * time.Second
			if sup.policy != RestartNever {
				t.Fatalf("policy = %v, want never", sup.policy)
			}

			done := make(chan error, 1)
			go func() { done <- sup.run() }()
			err := waitSupervisorDone(t, done, 3*time.Second)
			if tc.wantErrSub == "" {
				if err != nil {
					t.Fatalf("never clean exit returned error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("never failure exit err = %v, want %q", err, tc.wantErrSub)
			}

			if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("pid file not removed after policy stop: %v", statErr)
			}
			if _, statErr := os.Stat(daemonStatePath(pidFile)); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("state file not removed after policy stop: %v", statErr)
			}
		})
	}
}

func TestSupervisorRestartPolicyOnFailure(t *testing.T) {
	t.Run("clean exits without restart", func(t *testing.T) {
		resetDebugSafeForTest(t)
		pidFile := filepath.Join(t.TempDir(), "app.pid")
		d := newSupervisorDaemon(t, pidFile, "exit0")
		d.cfg.Daemon.RestartPolicy = RestartOnFailure
		sup := newDaemonSupervisor(d)
		sup.shutdownTimeout = 2 * time.Second

		done := make(chan error, 1)
		go func() { done <- sup.run() }()
		if err := waitSupervisorDone(t, done, 3*time.Second); err != nil {
			t.Fatalf("on-failure clean exit err = %v, want nil", err)
		}
		if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("pid file not removed: %v", statErr)
		}
		if _, statErr := os.Stat(daemonStatePath(pidFile)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("state file not removed: %v", statErr)
		}
	})

	t.Run("failure restarts", func(t *testing.T) {
		resetDebugSafeForTest(t)
		pidFile := filepath.Join(t.TempDir(), "app.pid")
		d := newSupervisorDaemon(t, pidFile, "exit1")
		d.cfg.Daemon.RestartPolicy = RestartOnFailure
		d.cfg.Daemon.RestartInitial = 30 * time.Millisecond
		d.cfg.Daemon.RestartMax = 80 * time.Millisecond
		d.cfg.Daemon.HealthyUptime = 10 * time.Second
		sup := newDaemonSupervisor(d)
		sup.shutdownTimeout = time.Second

		done := make(chan error, 1)
		go func() { done <- sup.run() }()

		first := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
			return rec.supervisor == d.pid && rec.worker > 0 && rec.liveWorker()
		})
		next := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
			return rec.supervisor == d.pid && rec.worker > 0 && rec.worker != first.worker && rec.liveWorker()
		})
		if next.worker == first.worker {
			t.Fatal("worker pid did not change after on-failure restart")
		}

		d.term()
		if err := waitSupervisorDone(t, done, 3*time.Second); err != nil {
			t.Fatalf("supervisor cancel err = %v, want nil", err)
		}
		if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("pid file not removed after cancel: %v", statErr)
		}
	})
}

func TestSupervisorCrashLoopPreservesState(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "exit1")
	d.cfg.Daemon.RestartInitial = 10 * time.Millisecond
	d.cfg.Daemon.RestartMax = 20 * time.Millisecond
	d.cfg.Daemon.RestartMaxCount = 2
	d.cfg.Daemon.RestartWindow = time.Second
	d.cfg.Daemon.RestartPolicy = RestartAlways
	d.cfg.Daemon.ShutdownTimeout = time.Second
	sup := newDaemonSupervisor(d)
	if sup.restartInitial != 10*time.Millisecond || sup.restartMax != 20*time.Millisecond ||
		sup.maxRestarts != 2 || sup.restartWindow != time.Second {
		t.Fatalf("crash-loop config not wired: %+v", sup)
	}

	done := make(chan error, 1)
	go func() { done <- sup.run() }()
	err := waitSupervisorDone(t, done, 5*time.Second)
	if !errors.Is(err, Err_App_CrashLoop) || !errors.Is(err, ErrAppCrashLoop) {
		t.Fatalf("crash-loop err = %v, want Err_App_CrashLoop", err)
	}
	if !strings.Contains(err.Error(), "2 restarts in 1s") {
		t.Fatalf("crash-loop err = %v, want restart window details", err)
	}
	if !sup.keepState {
		t.Fatal("crash-loop supervisor should keep state")
	}

	if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("pid file not removed after crash-loop: %v", statErr)
	}
	state, loadErr := LoadDaemonState(pidFile)
	if loadErr != nil {
		t.Fatalf("crash-loop state not preserved: %v", loadErr)
	}
	if state.SchemaVersion != daemonStateSchemaVersion || state.Status != "crash-loop" ||
		state.WorkerPid != 0 || state.SupervisorPid != d.pid {
		t.Fatalf("crash-loop state mismatch: %+v", state)
	}
	if state.LastExitError == "" || state.RestartCount < 3 {
		t.Fatalf("crash-loop diagnostics mismatch: %+v", state)
	}
}
