package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// testPidRecord builds a structurally valid pid record with session ids for
// the given pids. Unavailable (for example dead) pids get a placeholder sid so
// the record still parses but never matches liveness checks.
func testPidRecord(supervisor, worker int) pidRecord {
	rec := pidRecord{supervisor: supervisor, worker: worker}
	rec.supervisorSid = processSessionID(supervisor)
	if rec.supervisorSid <= 0 {
		rec.supervisorSid = 1
	}
	if worker > 0 {
		rec.workerSid = processSessionID(worker)
		if rec.workerSid <= 0 {
			rec.workerSid = 1
		}
	}
	return rec
}

func writePidRecordFile(t *testing.T, path string, rec pidRecord) string {
	t.Helper()
	content := formatPidRecord(rec)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return content
}

func TestPidFileWriteReadAtomicAndPerms(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.run.pid")

	if err := writePidFile(path, pidRecord{supervisor: 101, worker: 202, supervisorSid: 303, workerSid: 404}); err != nil {
		t.Fatalf("writePidFile error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pid file error: %v", err)
	}
	if string(data) != "101-202-303-404" {
		t.Fatalf("pid file content = %q, want 101-202-303-404", string(data))
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat pid file error: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Fatalf("pid file perm = %o, want 0644", got)
	}

	rec, err := readPidFile(path)
	if err != nil {
		t.Fatalf("readPidFile error: %v", err)
	}
	if rec.supervisor != 101 || rec.worker != 202 || rec.supervisorSid != 303 || rec.workerSid != 404 {
		t.Fatalf("record = %+v, want 101/202 sid 303/404", rec)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir error: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "app.run.pid" {
		t.Fatalf("temp file residue in dir: %v", entries)
	}

	if err := writePidFile(path, pidRecord{supervisor: 303, supervisorSid: 404}); err != nil {
		t.Fatalf("writePidFile sid record error: %v", err)
	}
	rec, err = readPidFile(path)
	if err != nil {
		t.Fatalf("readPidFile supervisor-only error: %v", err)
	}
	if rec.supervisor != 303 || rec.worker != 0 || rec.supervisorSid != 404 || rec.workerSid != 0 {
		t.Fatalf("supervisor-only record = %+v, want 303/0 sid 404/0", rec)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "303-0-404-0" {
		t.Fatalf("sid pid file content = %q, want 303-0-404-0", string(data))
	}
}

func TestPidFileReadFormats(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string
		super   int
		worker  int
		supSid  int
		wSid    int
	}{
		{name: "quad sids", content: "123-456-789-1011", super: 123, worker: 456, supSid: 789, wSid: 1011},
		{name: "quad worker zero", content: "123-0-456-0", super: 123, worker: 0, supSid: 456, wSid: 0},
		{name: "quad spaces", content: " 123-456-789-1011 \n", super: 123, worker: 456, supSid: 789, wSid: 1011},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".pid")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			rec, err := readPidFile(path)
			if err != nil {
				t.Fatalf("readPidFile(%q) error: %v", tc.content, err)
			}
			if rec.supervisor != tc.super || rec.worker != tc.worker ||
				rec.supervisorSid != tc.supSid || rec.workerSid != tc.wSid {
				t.Fatalf("readPidFile(%q) = %+v, want %d/%d sid %d/%d",
					tc.content, rec, tc.super, tc.worker, tc.supSid, tc.wSid)
			}
		})
	}
}

func TestPidFileReadInvalid(t *testing.T) {
	dir := t.TempDir()
	invalid := []string{
		"",
		"   \n",
		"not-a-pid",
		"123",
		"123-456",
		"1-2-3",
		"123-0-456",
		"1-2-3-4-5",
		"123-456--1-0",
		"123-456-789--1",
		"123-456-789-",
		"123-456-0-0",
		"123-456-789-0",
		"123-0-0-0",
		"0",
		"0-1",
		"0-0-1-0",
		"123-",
		"-123",
		"123--456",
		"12 34",
		"+123",
		"1.5",
		"1-abc",
	}

	for i, content := range invalid {
		path := filepath.Join(dir, fmt.Sprintf("bad-%d.pid", i))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readPidFile(path); !errors.Is(err, errInvalidPidFile) {
			t.Fatalf("readPidFile(%q) err = %v, want errInvalidPidFile", content, err)
		}
	}
}

func TestPidFileWriteMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	path := filepath.Join(dir, "app.pid")

	if err := writePidFile(path, pidRecord{supervisor: 1, supervisorSid: 2}); err == nil {
		t.Fatal("writePidFile should fail when parent dir is missing")
	}
	if err := acquirePidFile(path, os.Getpid()); err == nil {
		t.Fatal("acquirePidFile should fail when parent dir is missing")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing dir should not be created, stat err = %v", err)
	}
}

func TestPidFileAcquireExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.run.pid")
	pid := os.Getpid()

	if err := acquirePidFile(path, pid); err != nil {
		t.Fatalf("first acquirePidFile error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := formatPidRecord(newPidRecord(pid, 0))
	if string(data) != want {
		t.Fatalf("acquired content = %q, want %q", string(data), want)
	}
	rec, err := readPidFile(path)
	if err != nil {
		t.Fatalf("read acquired pid file error: %v", err)
	}
	if rec.supervisor != pid || rec.worker != 0 || rec.supervisorSid != processSessionID(pid) {
		t.Fatalf("acquired record = %+v, want supervisor=%d sid=%d", rec, pid, processSessionID(pid))
	}

	if err := acquirePidFile(path, pid+1); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("second acquire err = %v, want running error", err)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(data) {
		t.Fatalf("acquire overwrote existing file: %q -> %q", string(data), string(after))
	}
}

func TestPidFileAcquireStaleAndCorrupt(t *testing.T) {
	dead := deadPid(t)
	dir := t.TempDir()

	stale := filepath.Join(dir, "stale.pid")
	writePidRecordFile(t, stale, testPidRecord(dead, dead))
	if err := acquirePidFile(stale, os.Getpid()); err != nil {
		t.Fatalf("acquirePidFile over stale file error: %v", err)
	}
	rec, err := readPidFile(stale)
	if err != nil || rec.supervisor != os.Getpid() {
		t.Fatalf("stale acquire record = %+v, err = %v", rec, err)
	}

	corrupt := filepath.Join(dir, "corrupt.pid")
	if err := os.WriteFile(corrupt, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := acquirePidFile(corrupt, os.Getpid()); err != nil {
		t.Fatalf("acquirePidFile over corrupt file error: %v", err)
	}
	rec, err = readPidFile(corrupt)
	if err != nil || rec.supervisor != os.Getpid() {
		t.Fatalf("corrupt acquire record = %+v, err = %v", rec, err)
	}
}

func TestPidFileAcquireRunningRecord(t *testing.T) {
	dead := deadPid(t)
	helper := startHelper(t, "sleep", true)
	helper.waitReady(t)

	path := filepath.Join(t.TempDir(), "app.run.pid")
	content := writePidRecordFile(t, path, testPidRecord(dead, helper.pid))

	err := acquirePidFile(path, os.Getpid())
	if err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("acquirePidFile err = %v, want running error", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != content {
		t.Fatalf("running pid file changed: %q -> %q", content, string(data))
	}
}

func TestRemovePidFileIfOwned(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.run.pid")
	if err := writePidFile(path, pidRecord{supervisor: 4242, worker: 4343, supervisorSid: 1, workerSid: 2}); err != nil {
		t.Fatal(err)
	}

	removePidFileIfOwned(path, 1)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file removed by non-owner: %v", err)
	}

	removePidFileIfOwned(path, 4242)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned pid file still exists: %v", err)
	}

	corrupt := filepath.Join(dir, "corrupt.pid")
	if err := os.WriteFile(corrupt, []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	removePidFileIfOwned(corrupt, 4242)
	if _, err := os.Stat(corrupt); err != nil {
		t.Fatalf("corrupt pid file should remain: %v", err)
	}

	removePidFileIfOwned(filepath.Join(dir, "absent.pid"), 4242)
}

func TestPidRecordHelpers(t *testing.T) {
	dead := deadPid(t)
	alive := os.Getpid()

	if isProcessAlive(0) || isProcessAlive(-1) || isProcessAlive(dead) {
		t.Fatal("invalid or dead pids must not be alive")
	}
	if !isProcessAlive(alive) {
		t.Fatal("current pid must be alive")
	}

	rec := testPidRecord(alive, dead)
	if !rec.alive() || rec.allAlive() {
		t.Fatalf("record %+v alive/allAlive mismatch", rec)
	}
	pids := rec.pids()
	if len(pids) != 2 || pids[0] != alive || pids[1] != dead {
		t.Fatalf("pids = %v, want supervisor first", pids)
	}
	live := rec.livePids()
	if len(live) != 1 || live[0] != alive {
		t.Fatalf("livePids = %v, want [%d]", live, alive)
	}

	both := testPidRecord(alive, alive)
	if got := both.pids(); len(got) != 1 || got[0] != alive {
		t.Fatalf("duplicate pids = %v, want single pid", got)
	}

	zeroSid := pidRecord{supervisor: alive, worker: dead}
	if zeroSid.alive() || len(zeroSid.livePids()) != 0 {
		t.Fatalf("zero-sid record must never match liveness: %+v", zeroSid)
	}

	zero := pidRecord{}
	if zero.alive() || len(zero.pids()) != 0 || len(zero.livePids()) != 0 {
		t.Fatalf("zero record should have no pids: %+v", zero)
	}
}

func TestSignalProcess(t *testing.T) {
	dead := deadPid(t)
	if err := signalProcess(0, syscall.SIGTERM, false); err == nil {
		t.Fatal("signalProcess(0) should fail")
	}
	if err := signalProcess(dead, syscall.SIGTERM, false); err == nil {
		t.Fatal("signalProcess(dead pid) should fail")
	}

	helper := startHelper(t, "sleep", true)
	if err := signalProcess(helper.pid, syscall.Signal(0), true); err != nil {
		t.Fatalf("signalProcess group probe error: %v", err)
	}

	if err := signalProcess(dead, syscall.Signal(0), true); err == nil {
		t.Fatal("signalProcess(dead pid, group) should fail")
	}
}
