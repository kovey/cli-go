package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

var errInvalidPidFile = errors.New("invalid pid file")

// pidRecord stores the supervisor and worker process ids recorded in a pid file.
// A zero worker means the record only tracks the supervisor (legacy single pid
// format or the window between worker restarts).
type pidRecord struct {
	supervisor    int
	worker        int
	supervisorSid int
	workerSid     int
}

// newPidRecord builds a pid record capturing the session ids of the recorded
// processes so later liveness checks can detect pid reuse.
func newPidRecord(supervisor, worker int) pidRecord {
	rec := pidRecord{supervisor: supervisor, worker: worker}
	if supervisor > 0 {
		rec.supervisorSid = processSessionID(supervisor)
	}
	if worker > 0 {
		rec.workerSid = processSessionID(worker)
	}
	return rec
}

func formatPidRecord(rec pidRecord) string {
	if rec.supervisorSid > 0 || rec.workerSid > 0 {
		return fmt.Sprintf("%d-%d-%d-%d", rec.supervisor, rec.worker, rec.supervisorSid, rec.workerSid)
	}

	if rec.worker > 0 {
		return fmt.Sprintf("%d-%d", rec.supervisor, rec.worker)
	}

	return strconv.Itoa(rec.supervisor)
}

func parsePidPart(part string) (int, error) {
	if part == "" {
		return 0, errInvalidPidFile
	}

	for _, r := range part {
		if r < '0' || r > '9' {
			return 0, errInvalidPidFile
		}
	}

	pid, err := strconv.Atoi(part)
	if err != nil {
		return 0, fmt.Errorf("%w: %s", errInvalidPidFile, part)
	}

	return pid, nil
}

func readPidFile(path string) (pidRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return pidRecord{}, err
	}

	raw := strings.TrimSpace(string(data))
	if raw == "" {
		return pidRecord{}, fmt.Errorf("%w: empty", errInvalidPidFile)
	}

	parts := strings.Split(raw, "-")
	if len(parts) != 1 && len(parts) != 2 && len(parts) != 4 {
		return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
	}

	supervisor, err := parsePidPart(parts[0])
	if err != nil || supervisor <= 0 {
		return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
	}

	rec := pidRecord{supervisor: supervisor}
	if len(parts) >= 2 {
		rec.worker, err = parsePidPart(parts[1])
		if err != nil {
			return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
		}
	}

	if len(parts) == 4 {
		rec.supervisorSid, err = parsePidPart(parts[2])
		if err != nil {
			return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
		}
		rec.workerSid, err = parsePidPart(parts[3])
		if err != nil {
			return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
		}
	}

	return rec, nil
}

// writePidFile writes the record atomically: a temp file in the same directory
// is synced, chmodded to 0644 and renamed over path.
func writePidFile(path string, rec pidRecord) error {
	if path == "" {
		return errors.New("pid file path is empty")
	}

	if rec.supervisor <= 0 || rec.worker < 0 || rec.supervisorSid < 0 || rec.workerSid < 0 {
		return fmt.Errorf("invalid pid record: supervisor[%d] worker[%d] supervisorSid[%d] workerSid[%d]",
			rec.supervisor, rec.worker, rec.supervisorSid, rec.workerSid)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".pidfile-*")
	if err != nil {
		return err
	}

	tmpName := tmp.Name()
	if err := writeTempPidFile(tmp, formatPidRecord(rec)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	return nil
}

func writeTempPidFile(tmp *os.File, content string) error {
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}

	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}

	return tmp.Close()
}

func createPidFileExclusive(path string, pid int) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	if _, err := file.WriteString(formatPidRecord(newPidRecord(pid, 0))); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}

	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}

	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}

	return nil
}

// acquirePidFile exclusively creates path for pid. Existing stale or corrupt
// files are removed and creation is retried once; live records report running.
func acquirePidFile(path string, pid int) error {
	if path == "" {
		return errors.New("pid file path is empty")
	}

	if pid <= 0 {
		return fmt.Errorf("invalid pid[%d]", pid)
	}

	err := createPidFileExclusive(path, pid)
	if err == nil {
		return nil
	}

	if !errors.Is(err, os.ErrExist) {
		return err
	}

	if err := removeStalePidFile(path); err != nil {
		return err
	}

	if err := createPidFileExclusive(path, pid); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}

	return fmt.Errorf("pid file[%s] already exists and is running", path)
}

func removeStalePidFile(path string) error {
	rec, err := readPidFile(path)
	if err != nil {
		if errors.Is(err, errInvalidPidFile) {
			return removePidPath(path)
		}

		return err
	}

	if rec.alive() {
		return fmt.Errorf("pid file[%s] is running, supervisor[%d] worker[%d]", path, rec.supervisor, rec.worker)
	}

	return removePidPath(path)
}

func removePidPath(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}

// removePidFileIfOwned removes path only when it is valid and still owned by owner.
func removePidFileIfOwned(path string, owner int) {
	if path == "" || owner <= 0 {
		return
	}

	rec, err := readPidFile(path)
	if err != nil || rec.supervisor != owner {
		return
	}

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		defaultLogger.Warn("remove pid file[%s] error: %s", path, err)
	}
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// processSessionID returns the session id of pid, or 0 when unavailable.
func processSessionID(pid int) int {
	if pid <= 0 {
		return 0
	}

	sid, err := syscall.Getsid(pid)
	if err != nil || sid <= 0 {
		return 0
	}

	return sid
}

// pidMatches reports whether pid is alive and still belongs to sid. A
// non-positive sid degrades to a plain liveness check for legacy pid files.
func pidMatches(pid, sid int) bool {
	if !isProcessAlive(pid) {
		return false
	}

	if sid <= 0 {
		return true
	}

	return processSessionID(pid) == sid
}

// signalProcess sends sig to pid, or to its process group when group is true
// and falls back to pid when the group does not exist.
func signalProcess(pid int, sig syscall.Signal, group bool) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid[%d]", pid)
	}

	if !group {
		return syscall.Kill(pid, sig)
	}

	err := syscall.Kill(-pid, sig)
	if err == nil {
		return nil
	}

	if errors.Is(err, syscall.ESRCH) {
		return syscall.Kill(pid, sig)
	}

	return err
}

func (rec pidRecord) pids() []int {
	pids := make([]int, 0, 2)
	if rec.supervisor > 0 {
		pids = append(pids, rec.supervisor)
	}

	if rec.worker > 0 && rec.worker != rec.supervisor {
		pids = append(pids, rec.worker)
	}

	return pids
}

func (rec pidRecord) liveSupervisor() bool {
	return pidMatches(rec.supervisor, rec.supervisorSid)
}

func (rec pidRecord) liveWorker() bool {
	return pidMatches(rec.worker, rec.workerSid)
}

func (rec pidRecord) livePids() []int {
	live := make([]int, 0, 2)
	if rec.liveSupervisor() {
		live = append(live, rec.supervisor)
	}

	if rec.worker > 0 && rec.worker != rec.supervisor && rec.liveWorker() {
		live = append(live, rec.worker)
	}

	return live
}

func (rec pidRecord) alive() bool {
	return rec.liveSupervisor() || rec.liveWorker()
}

func (rec pidRecord) allAlive() bool {
	return rec.liveSupervisor() && rec.liveWorker()
}
