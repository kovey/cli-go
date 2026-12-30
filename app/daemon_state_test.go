package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitDaemonState(t *testing.T, pidFile string, cond func(*DaemonState) bool) *DaemonState {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, err := LoadDaemonState(pidFile)
		if err == nil && cond(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("daemon state[%s] did not match condition within 3s", daemonStatePath(pidFile))
	return nil
}

func TestDaemonStateWriteLoadFields(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	path := daemonStatePath(pidFile)
	if path != pidFile+".state.json" {
		t.Fatalf("daemonStatePath = %q, want %q", path, pidFile+".state.json")
	}

	exitAt := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	startedAt := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Second)
	heartbeatAt := time.Now().UTC().Add(-3 * time.Second).Truncate(time.Second)
	st := &DaemonState{
		AppName:         "demo",
		SupervisorPid:   4321,
		WorkerPid:       4322,
		Status:          "running",
		Ready:           true,
		Healthy:         true,
		RestartCount:    2,
		LastReadyError:  "warming",
		LastHealthError: "db slow",
		LastExitError:   "exit status 1",
		LastExitAt:      exitAt,
		LastStartedAt:   startedAt,
		LastHeartbeatAt: heartbeatAt,
	}

	if err := writeDaemonState(path, st); err != nil {
		t.Fatalf("writeDaemonState error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat state file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("state file mode = %o, want 644", perm)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("state file is not valid JSON: %v", err)
	}
	for _, key := range []string{
		"schema_version", "app_name", "supervisor_pid", "worker_pid",
		"status", "ready", "healthy", "restart_count",
		"last_ready_error", "last_health_error", "last_exit_error",
		"last_exit_at", "last_started_at", "last_heartbeat_at", "updated_at",
	} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("state file missing key %q", key)
		}
	}

	loaded, err := LoadDaemonState(pidFile)
	if err != nil {
		t.Fatalf("LoadDaemonState error: %v", err)
	}
	if daemonStateSchemaVersion != 2 {
		t.Fatalf("daemonStateSchemaVersion = %d, want 2", daemonStateSchemaVersion)
	}
	if loaded.SchemaVersion != daemonStateSchemaVersion {
		t.Fatalf("SchemaVersion = %d, want %d", loaded.SchemaVersion, daemonStateSchemaVersion)
	}
	if loaded.Status != "running" || !loaded.Ready || !loaded.Healthy {
		t.Fatalf("loaded lifecycle state mismatch: %+v", loaded)
	}
	if loaded.LastHealthError != "db slow" || loaded.LastReadyError != "warming" {
		t.Fatalf("loaded health/ready error mismatch: %+v", loaded)
	}
	if !loaded.LastHeartbeatAt.Equal(heartbeatAt) {
		t.Fatalf("LastHeartbeatAt mismatch: %+v", loaded)
	}
	if loaded.AppName != "demo" || loaded.SupervisorPid != 4321 || loaded.WorkerPid != 4322 || loaded.RestartCount != 2 {
		t.Fatalf("loaded state mismatch: %+v", loaded)
	}
	if loaded.LastExitError != "exit status 1" {
		t.Fatalf("LastExitError = %q", loaded.LastExitError)
	}
	if !loaded.LastExitAt.Equal(exitAt) || !loaded.LastStartedAt.Equal(startedAt) {
		t.Fatalf("timestamps mismatch: %+v", loaded)
	}
	if loaded.UpdatedAt.IsZero() {
		t.Fatal("UpdatedAt should be set")
	}

	d := NewDaemon("demo")
	d.pidFile = pidFile
	viaDaemon, err := d.State()
	if err != nil {
		t.Fatalf("Daemon.State error: %v", err)
	}
	if *viaDaemon != *loaded {
		t.Fatalf("Daemon.State = %+v, LoadDaemonState = %+v", *viaDaemon, *loaded)
	}
}

func TestLoadDaemonStateErrors(t *testing.T) {
	dir := t.TempDir()

	if _, err := LoadDaemonState(""); err == nil {
		t.Fatal("LoadDaemonState with empty pid file should fail")
	}

	missingPid := filepath.Join(dir, "missing.pid")
	if _, err := LoadDaemonState(missingPid); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing state err = %v, want os.ErrNotExist", err)
	}
	d := NewDaemon("state-missing")
	d.pidFile = missingPid
	if _, err := d.State(); err == nil {
		t.Fatal("Daemon.State with missing state should fail")
	}

	corruptPid := filepath.Join(dir, "corrupt.pid")
	if err := os.WriteFile(daemonStatePath(corruptPid), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDaemonState(corruptPid); err == nil {
		t.Fatal("LoadDaemonState with corrupt JSON should fail")
	}
	dCorrupt := NewDaemon("state-corrupt")
	dCorrupt.pidFile = corruptPid
	if _, err := dCorrupt.State(); err == nil {
		t.Fatal("Daemon.State with corrupt state should fail")
	}

	zeroPid := filepath.Join(dir, "zero.pid")
	if err := os.WriteFile(daemonStatePath(zeroPid), []byte(`{"schema_version":2,"app_name":"x","supervisor_pid":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDaemonState(zeroPid); err == nil {
		t.Fatal("LoadDaemonState with supervisor_pid 0 should fail")
	}

	negPid := filepath.Join(dir, "neg.pid")
	if err := os.WriteFile(daemonStatePath(negPid), []byte(`{"schema_version":2,"app_name":"x","supervisor_pid":-5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDaemonState(negPid); err == nil {
		t.Fatal("LoadDaemonState with negative supervisor_pid should fail")
	}

	schema3 := filepath.Join(dir, "schema3.pid")
	if err := os.WriteFile(daemonStatePath(schema3), []byte(`{"schema_version":3,"app_name":"x","supervisor_pid":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDaemonState(schema3); err == nil || !strings.Contains(err.Error(), "schema_version") {
		t.Fatalf("LoadDaemonState with schema 3 err = %v, want schema_version error", err)
	}

	negSchema := filepath.Join(dir, "negschema.pid")
	if err := os.WriteFile(daemonStatePath(negSchema), []byte(`{"schema_version":-1,"app_name":"x","supervisor_pid":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDaemonState(negSchema); err == nil {
		t.Fatal("LoadDaemonState with negative schema_version should fail")
	}

	for _, oldSchema := range []int{0, 1} {
		oldPid := filepath.Join(dir, fmt.Sprintf("old%d.pid", oldSchema))
		raw := fmt.Sprintf(`{"schema_version":%d,"app_name":"x","supervisor_pid":10}`, oldSchema)
		if err := os.WriteFile(daemonStatePath(oldPid), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		st, err := LoadDaemonState(oldPid)
		if err == nil || !strings.Contains(err.Error(), "schema_version") {
			t.Fatalf("old schema %d load err=%v state=%+v, want schema_version error", oldSchema, err, st)
		}
	}

	missingSchema := filepath.Join(dir, "missing-schema.pid")
	if err := os.WriteFile(daemonStatePath(missingSchema), []byte(`{"app_name":"x","supervisor_pid":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDaemonState(missingSchema); err == nil {
		t.Fatal("LoadDaemonState without schema_version should fail")
	}

	empty := NewDaemon("state-empty")
	if _, err := empty.State(); err == nil {
		t.Fatal("Daemon.State without pid file should fail")
	}
}

func TestRemoveDaemonStateIfOwned(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "app.pid")
	path := daemonStatePath(pidFile)
	st := &DaemonState{AppName: "demo", SupervisorPid: 111, WorkerPid: 222}
	if err := writeDaemonState(path, st); err != nil {
		t.Fatal(err)
	}

	removeDaemonStateIfOwned(path, 999)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("non-owner removed state file: %v", err)
	}

	removeDaemonStateIfOwned("", 111)
	removeDaemonStateIfOwned(path, 0)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no-op calls removed state file: %v", err)
	}

	removeDaemonStateIfOwned(path, 111)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owner state file not removed: %v", err)
	}

	removeDaemonStateIfOwned(path, 111)

	corrupt := filepath.Join(dir, "corrupt.pid.state.json")
	if err := os.WriteFile(corrupt, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	removeDaemonStateIfOwned(corrupt, 111)
	if _, err := os.Stat(corrupt); err != nil {
		t.Fatalf("corrupt state file should not be removed: %v", err)
	}
}

func TestWriteDaemonStateErrors(t *testing.T) {
	st := &DaemonState{AppName: "demo", SupervisorPid: 1}
	if err := writeDaemonState("", st); err == nil {
		t.Fatal("writeDaemonState with empty path should fail")
	}
	if err := writeDaemonState(filepath.Join(t.TempDir(), "x"), nil); err == nil {
		t.Fatal("writeDaemonState with nil state should fail")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeDaemonState(target, st); err == nil {
		t.Fatal("writeDaemonState over a directory should fail")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "target" {
		t.Fatalf("temp file left behind after failed write: %v", entries)
	}
}

func runSupervisorTest(t *testing.T, d *Daemon, sup *daemonSupervisor) (chan error, chan struct{}) {
	t.Helper()
	errCh := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		errCh <- sup.run()
	}()

	t.Cleanup(func() {
		d.term()
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
		}
	})
	return errCh, finished
}

func TestSupervisorStateInitialAndCleanup(t *testing.T) {
	resetDebugSafeForTest(t)
	ready := filepath.Join(t.TempDir(), "worker.ready")
	t.Setenv(helperReadyEnv, ready)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "term")
	sup := newDaemonSupervisor(d)
	sup.restartInitial = 50 * time.Millisecond
	sup.restartMax = 100 * time.Millisecond
	sup.shutdownTimeout = 2 * time.Second

	errCh, _ := runSupervisorTest(t, d, sup)

	rec := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.allAlive()
	})
	waitForFile(t, ready, 2*time.Second)

	state := waitDaemonState(t, pidFile, func(st *DaemonState) bool {
		return st.WorkerPid == rec.worker && st.RestartCount == 0
	})
	if state.AppName != d.name || state.SupervisorPid != d.pid {
		t.Fatalf("unexpected state identity: %+v", state)
	}
	if state.LastStartedAt.IsZero() || state.UpdatedAt.IsZero() {
		t.Fatalf("timestamps should be set: %+v", state)
	}
	if !state.LastExitAt.IsZero() || state.LastExitError != "" {
		t.Fatalf("exit fields should be empty before exit: %+v", state)
	}

	viaDaemon, err := d.State()
	if err != nil {
		t.Fatalf("Daemon.State error: %v", err)
	}
	if *viaDaemon != *state {
		t.Fatalf("Daemon.State = %+v, LoadDaemonState = %+v", *viaDaemon, *state)
	}

	d.term()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop after cancel")
	}

	if _, err := os.Stat(daemonStatePath(pidFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state file not removed after graceful stop: %v", err)
	}
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file not removed after graceful stop: %v", err)
	}
}

func TestSupervisorStateRestartTracking(t *testing.T) {
	resetDebugSafeForTest(t)
	pidFile := filepath.Join(t.TempDir(), "app.pid")
	d := newSupervisorDaemon(t, pidFile, "exit1")
	sup := newDaemonSupervisor(d)
	sup.restartInitial = 30 * time.Millisecond
	sup.restartMax = 80 * time.Millisecond
	sup.healthyUptime = 10 * time.Second
	sup.shutdownTimeout = time.Second

	errCh, _ := runSupervisorTest(t, d, sup)

	first := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && isProcessAlive(rec.worker)
	})
	restarted := waitPidRecord(t, pidFile, func(rec pidRecord) bool {
		return rec.supervisor == d.pid && rec.worker > 0 && rec.worker != first.worker && isProcessAlive(rec.worker)
	})

	state := waitDaemonState(t, pidFile, func(st *DaemonState) bool {
		return st.WorkerPid == restarted.worker && st.RestartCount >= 1
	})
	if state.AppName != d.name || state.SupervisorPid != d.pid {
		t.Fatalf("unexpected state identity: %+v", state)
	}
	if !strings.Contains(state.LastExitError, "exit") {
		t.Fatalf("LastExitError = %q, want exit error text", state.LastExitError)
	}
	if state.LastExitAt.IsZero() || state.LastStartedAt.IsZero() || state.UpdatedAt.IsZero() {
		t.Fatalf("timestamps should be set: %+v", state)
	}

	d.term()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("supervisor run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor did not stop after cancel")
	}
	if _, err := os.Stat(daemonStatePath(pidFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state file not removed after stop: %v", err)
	}
}
