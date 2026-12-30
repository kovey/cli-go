package app

import (
	"os"
	"path/filepath"
	"testing"
)

func chdirTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(original); err != nil {
			t.Errorf("restore cwd: %v", err)
		}
	})
	return dir
}

func writeDotEnv(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
}

func preserveEnv(t *testing.T, keys ...string) {
	t.Helper()
	type saved struct {
		value string
		ok    bool
	}
	previous := make(map[string]saved, len(keys))
	for _, key := range keys {
		value, ok := os.LookupEnv(key)
		previous[key] = saved{value: value, ok: ok}
		_ = os.Unsetenv(key)
	}
	t.Cleanup(func() {
		for _, key := range keys {
			prev := previous[key]
			if prev.ok {
				_ = os.Setenv(key, prev.value)
				continue
			}
			_ = os.Unsetenv(key)
		}
	})
}

func TestNewLoadsEnvFileWithoutInitSideEffect(t *testing.T) {
	const key = "CLI_GO_APP_ENV_FILE_KEY"
	preserveEnv(t, key, "APP_NAME")
	dir := chdirTempDir(t)
	writeDotEnv(t, dir, key+"=from-dotenv\nAPP_NAME=dotenv-app\n")

	if _, ok := os.LookupEnv(key); ok {
		t.Fatal(".env must not be loaded before an app is constructed")
	}

	a := New("")
	if a.Name() != "dotenv-app" {
		t.Fatalf("app name = %q, want dotenv-app from .env", a.Name())
	}
	if got := os.Getenv(key); got != "from-dotenv" {
		t.Fatalf("env key = %q, want from-dotenv", got)
	}
}

func TestLegacyNewDaemonLoadsDefaultEnvFile(t *testing.T) {
	const key = "CLI_GO_LEGACY_ENV_FILE_KEY"
	preserveEnv(t, key)
	dir := chdirTempDir(t)
	writeDotEnv(t, dir, key+"=legacy-loaded\n")

	d := NewDaemon("legacy-env")
	if d.cfg.EnvFile != ".env" {
		t.Fatalf("legacy EnvFile = %q, want .env", d.cfg.EnvFile)
	}
	if d.cfg.Daemon != (DaemonConfig{}) {
		t.Fatalf("legacy DaemonConfig should stay zero: %+v", d.cfg.Daemon)
	}
	if got := os.Getenv(key); got != "legacy-loaded" {
		t.Fatalf("env key = %q, want legacy-loaded", got)
	}
}

func TestWithoutEnvSkipsDotEnvLoad(t *testing.T) {
	const key = "CLI_GO_APP_ENV_SKIP_KEY"
	preserveEnv(t, key)
	dir := chdirTempDir(t)
	writeDotEnv(t, dir, key+"=should-not-load\n")

	_ = New("without-env", WithoutEnv(), WithLogger(&captureLogger{}))
	if _, ok := os.LookupEnv(key); ok {
		t.Fatal("WithoutEnv must skip loading .env")
	}
}

func TestEnvFileLoadFailureOnlyWarns(t *testing.T) {
	preserveEnv(t)
	dir := chdirTempDir(t)
	writeDotEnv(t, dir, "BROKEN_LINE_WITHOUT_EQUALS\n")

	log := &captureLogger{}
	a := New("broken-env-app", WithLogger(log))
	if a.Name() != "broken-env-app" {
		t.Fatalf("app name = %q", a.Name())
	}
	if !log.contains("load env[.env] error") {
		t.Fatalf("expected load warning, got %v", log.entries)
	}
}
