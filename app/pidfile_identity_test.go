package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatPidRecordSids(t *testing.T) {
	cases := []struct {
		name string
		rec  pidRecord
		want string
	}{
		{name: "supervisor only", rec: pidRecord{supervisor: 101}, want: "101-0-0-0"},
		{name: "pair", rec: pidRecord{supervisor: 101, worker: 202}, want: "101-202-0-0"},
		{name: "pair zero worker", rec: pidRecord{supervisor: 101, worker: 0}, want: "101-0-0-0"},
		{name: "supervisor sid", rec: pidRecord{supervisor: 101, supervisorSid: 303}, want: "101-0-303-0"},
		{name: "both sids", rec: pidRecord{supervisor: 101, worker: 202, supervisorSid: 303, workerSid: 404}, want: "101-202-303-404"},
		{name: "worker sid only", rec: pidRecord{supervisor: 101, worker: 202, workerSid: 404}, want: "101-202-0-404"},
	}

	for _, tc := range cases {
		if got := formatPidRecord(tc.rec); got != tc.want {
			t.Fatalf("%s: formatPidRecord(%+v) = %q, want %q", tc.name, tc.rec, got, tc.want)
		}
	}
}

func TestPidFileWriteRejectsInvalidSids(t *testing.T) {
	dir := t.TempDir()
	cases := []pidRecord{
		{supervisor: 101},
		{supervisor: 101, supervisorSid: -1},
		{supervisor: 101, supervisorSid: 1, worker: 202},
		{supervisor: 101, supervisorSid: 1, worker: 202, workerSid: -1},
		{supervisor: 101, supervisorSid: 1, worker: -1},
		{supervisor: 0, supervisorSid: 1},
	}
	for i, rec := range cases {
		path := filepath.Join(dir, fmt.Sprintf("negative-%d.pid", i))
		if err := writePidFile(path, rec); err == nil {
			t.Fatalf("writePidFile(%+v) should fail for invalid record", rec)
		}
	}
}

func TestNewPidRecordSids(t *testing.T) {
	pid := os.Getpid()
	actualSid := processSessionID(pid)
	if actualSid <= 0 {
		t.Skip("test process session id unavailable")
	}

	rec := newPidRecord(pid, 0)
	if rec.supervisor != pid || rec.worker != 0 || rec.supervisorSid != actualSid || rec.workerSid != 0 {
		t.Fatalf("newPidRecord(pid, 0) = %+v, want sid=%d", rec, actualSid)
	}
	if processSessionID(0) != 0 || processSessionID(-1) != 0 {
		t.Fatal("processSessionID on invalid pid must return 0")
	}
}

func TestPidIdentityLiveness(t *testing.T) {
	pid := os.Getpid()
	actualSid := processSessionID(pid)
	if actualSid <= 0 {
		t.Skip("test process session id unavailable")
	}
	wrongSid := actualSid + 1
	dead := deadPid(t)

	good := pidRecord{supervisor: pid, supervisorSid: actualSid}
	if !good.liveSupervisor() || !good.alive() || good.allAlive() {
		t.Fatalf("good record %+v liveness mismatch", good)
	}
	if live := good.livePids(); len(live) != 1 || live[0] != pid {
		t.Fatalf("good livePids = %v, want [%d]", live, pid)
	}

	reused := pidRecord{supervisor: pid, supervisorSid: wrongSid}
	if reused.liveSupervisor() || reused.alive() || reused.allAlive() || len(reused.livePids()) != 0 {
		t.Fatalf("pid reuse record %+v must be treated as stale", reused)
	}

	zeroSid := pidRecord{supervisor: pid}
	if zeroSid.liveSupervisor() || zeroSid.alive() || len(zeroSid.livePids()) != 0 {
		t.Fatalf("zero-sid record %+v must not match liveness", zeroSid)
	}

	workerReused := pidRecord{supervisor: dead, worker: pid, workerSid: wrongSid}
	if workerReused.liveWorker() || workerReused.alive() || len(workerReused.livePids()) != 0 {
		t.Fatalf("worker pid reuse record %+v must be stale", workerReused)
	}

	both := pidRecord{supervisor: pid, worker: pid, supervisorSid: actualSid, workerSid: actualSid}
	if !both.allAlive() || !both.alive() {
		t.Fatalf("both alive record %+v should be alive", both)
	}
	if live := both.livePids(); len(live) != 1 || live[0] != pid {
		t.Fatalf("dedupe livePids = %v, want [%d]", live, pid)
	}
}

func TestPidIdentityPrecheckRemovesReusedPidFile(t *testing.T) {
	fakeArgsNoGoRun(t)
	pid := os.Getpid()
	actualSid := processSessionID(pid)
	if actualSid <= 0 {
		t.Skip("test process session id unavailable")
	}
	wrong := pidRecord{supervisor: pid, supervisorSid: actualSid + 1}
	path := filepath.Join(t.TempDir(), "reused.pid")
	if err := writePidFile(path, wrong); err != nil {
		t.Fatal(err)
	}

	if err := daemonStartPrecheck("app", path); err != nil {
		t.Fatalf("reused pid precheck error: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reused pid file not removed: %v", err)
	}

	live := filepath.Join(t.TempDir(), "live.pid")
	if err := writePidFile(live, pidRecord{supervisor: pid, supervisorSid: actualSid}); err != nil {
		t.Fatal(err)
	}
	err := daemonStartPrecheck("app", live)
	if err == nil || !strings.Contains(err.Error(), "is running") {
		t.Fatalf("matching sid precheck err = %v, want is running", err)
	}
}

func TestCommandsIgnoreReusedPidRecord(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	pid := os.Getpid()
	actualSid := processSessionID(pid)
	if actualSid <= 0 {
		t.Skip("test process session id unavailable")
	}

	for _, command := range []string{"reload", "stop", "kill"} {
		pidFile := filepath.Join(t.TempDir(), "reused.pid")
		rec := pidRecord{supervisor: pid, supervisorSid: actualSid + 1}
		if err := writePidFile(pidFile, rec); err != nil {
			t.Fatal(err)
		}
		d := newTestDaemon("test-reused-"+command, pidFile)
		var err error
		switch command {
		case "reload":
			err = d._reload()
		case "stop":
			err = d._stop()
		case "kill":
			err = d._kill()
		}
		if err == nil || !strings.Contains(err.Error(), "not running") {
			t.Fatalf("%s reused pid err = %v, want not running", command, err)
		}
		if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("%s reused pid file not cleaned: %v", command, statErr)
		}
		// The current test process must never receive a signal from a stale record.
		if !isProcessAlive(pid) {
			t.Fatalf("%s signaled the unrelated current process", command)
		}
	}
}

func TestCommandsReadingMatchingSidRecord(t *testing.T) {
	resetDebugForTest(t, &bytes.Buffer{})
	pid := os.Getpid()
	actualSid := processSessionID(pid)
	if actualSid <= 0 {
		t.Skip("test process session id unavailable")
	}
	pidFile := filepath.Join(t.TempDir(), "live.pid")
	if err := writePidFile(pidFile, newPidRecord(pid, 0)); err != nil {
		t.Fatal(err)
	}
	d := newTestDaemon("test-live-record", pidFile)

	rec, ok := d.runningPidRecord()
	if !ok || rec.supervisor != pid || rec.supervisorSid != actualSid {
		t.Fatalf("runningPidRecord = %+v ok=%v, want supervisor=%d sid=%d", rec, ok, pid, actualSid)
	}
	if got := d.getPid(); got != pid {
		t.Fatalf("getPid = %d, want %d", got, pid)
	}
	if got := d.getPidAndChildPid(); len(got) != 1 || got[0] != pid {
		t.Fatalf("getPidAndChildPid = %v, want [%d]", got, pid)
	}
}
