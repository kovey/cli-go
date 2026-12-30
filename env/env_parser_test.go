package env

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func loadContent(t *testing.T, content string) error {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env.test")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp env: %v", err)
	}
	return Load(path)
}

func requireEnv(t *testing.T, key, want string) {
	t.Helper()
	got, ok := os.LookupEnv(key)
	if !ok {
		t.Fatalf("%s not set", key)
	}
	if got != want {
		t.Fatalf("%s = %q, want %q", key, got, want)
	}
}

func requireEnvUnset(t *testing.T, key string) {
	t.Helper()
	if val, ok := os.LookupEnv(key); ok {
		t.Fatalf("%s should not be set, got %q", key, val)
	}
}

func TestLoadExportAndComments(t *testing.T) {
	t.Cleanup(func() {
		os.Unsetenv("ENV_EXPORT_KEY")
		os.Unsetenv("ENV_EXPORT_SPACED")
		os.Unsetenv("ENV_EXPORT_COMMENT_KEY")
	})
	content := "export ENV_EXPORT_KEY=export-value\n" +
		"export   ENV_EXPORT_SPACED = spaced value \n" +
		"  # leading space comment\n" +
		"  ; semicolon comment\n" +
		"  -- dash comment\n" +
		"  // slash comment\n" +
		"ENV_EXPORT_COMMENT_KEY=ok\n"
	if err := loadContent(t, content); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	requireEnv(t, "ENV_EXPORT_KEY", "export-value")
	requireEnv(t, "ENV_EXPORT_SPACED", "spaced value")
	requireEnv(t, "ENV_EXPORT_COMMENT_KEY", "ok")
}

func TestLoadDoubleQuotedValues(t *testing.T) {
	t.Cleanup(func() {
		os.Unsetenv("ENV_DQ_NEWLINE")
		os.Unsetenv("ENV_DQ_ESCAPES")
		os.Unsetenv("ENV_DQ_EMPTY")
	})
	content := "ENV_DQ_NEWLINE=\"line1\\nline2\"\n" +
		"ENV_DQ_ESCAPES = \"say \\\"hi\\\" \\\\ tab\\tend\"  \n" +
		"ENV_DQ_EMPTY=\"\"\n"
	if err := loadContent(t, content); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	requireEnv(t, "ENV_DQ_NEWLINE", "line1\nline2")
	requireEnv(t, "ENV_DQ_ESCAPES", "say \"hi\" \\ tab\tend")
	requireEnv(t, "ENV_DQ_EMPTY", "")
}

func TestLoadSingleQuotedValues(t *testing.T) {
	t.Cleanup(func() {
		os.Unsetenv("ENV_SQ_PLAIN")
		os.Unsetenv("ENV_SQ_ESCAPE")
		os.Unsetenv("ENV_SQ_BACKSLASH")
	})
	content := "ENV_SQ_PLAIN='plain value = stays'\n" +
		"ENV_SQ_ESCAPE='it\\'s fine'\n" +
		"ENV_SQ_BACKSLASH='a\\nb'\n"
	if err := loadContent(t, content); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	requireEnv(t, "ENV_SQ_PLAIN", "plain value = stays")
	requireEnv(t, "ENV_SQ_ESCAPE", "it's fine")
	requireEnv(t, "ENV_SQ_BACKSLASH", "a\\nb")
}

func TestLoadInvalidLinesAreAtomic(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"empty export", "ENV_ATOMIC_OK=1\nexport \n"},
		{"export no equals", "ENV_ATOMIC_OK=1\nexport EXPORT_ONLY\n"},
		{"unterminated double quote", "ENV_ATOMIC_OK=1\nENV_BAD=\"open\n"},
		{"unterminated single quote", "ENV_ATOMIC_OK=1\nENV_BAD='open\n"},
		{"invalid double escape", "ENV_ATOMIC_OK=1\nENV_BAD=\"bad\\q\"\n"},
		{"double quote trailing", "ENV_ATOMIC_OK=1\nENV_BAD=\"a\" extra\n"},
		{"single quote trailing", "ENV_ATOMIC_OK=1\nENV_BAD='a' extra\n"},
		{"invalid key digit", "ENV_ATOMIC_OK=1\n1BAD=value\n"},
		{"invalid key space", "ENV_ATOMIC_OK=1\nBAD KEY=value\n"},
		{"empty key", "ENV_ATOMIC_OK=1\n=value\n"},
		{"no equals", "ENV_ATOMIC_OK=1\nNO_EQUALS_HERE\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			os.Unsetenv("ENV_ATOMIC_OK")
			os.Unsetenv("ENV_BAD")
			t.Cleanup(func() {
				os.Unsetenv("ENV_ATOMIC_OK")
				os.Unsetenv("ENV_BAD")
			})
			if err := loadContent(t, tc.content); err == nil {
				t.Fatal("expected parse error, got nil")
			}
			requireEnvUnset(t, "ENV_ATOMIC_OK")
			requireEnvUnset(t, "ENV_BAD")
		})
	}
}

func TestLoadEmptyFileAndDuplicates(t *testing.T) {
	t.Cleanup(func() { os.Unsetenv("ENV_DUP_KEY") })
	if err := loadContent(t, ""); err != nil {
		t.Fatalf("empty file should return nil, got %v", err)
	}
	if err := loadContent(t, "\n \n# only comments\n; more\n"); err != nil {
		t.Fatalf("comment-only file should return nil, got %v", err)
	}

	if err := loadContent(t, "ENV_DUP_KEY=first\nENV_DUP_KEY=second\n"); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	requireEnv(t, "ENV_DUP_KEY", "second")
}

func TestErrKeyNotFound(t *testing.T) {
	if ErrKeyNotFound == nil || ErrKeyNotFound.Error() != "key not found" {
		t.Fatalf("ErrKeyNotFound = %v, want key not found sentinel", ErrKeyNotFound)
	}
}

func TestConcurrentHasEnvAndLoadDefault(t *testing.T) {
	const key = "ENV_CONCURRENT_LOAD_KEY"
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
		os.Unsetenv(key)
	})
	if err := os.WriteFile(Default, []byte(key+"=concurrent\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = HasEnv()
				_ = CheckDefault()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if err := LoadDefault(time.Now()); err != nil {
					t.Errorf("LoadDefault: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	requireEnv(t, key, "concurrent")
}
