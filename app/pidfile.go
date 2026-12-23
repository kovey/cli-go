package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/kovey/debug-go/debug"
)

var errInvalidPidFile = errors.New("invalid pid file")

// pidRecord stores the supervisor and worker process ids recorded in a pid file.
// A zero worker means the record only tracks the supervisor (legacy single pid
// format or the window between worker restarts).
type pidRecord struct {
	supervisor int
	worker     int
}

func formatPidRecord(rec pidRecord) string {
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
	if len(parts) > 2 {
		return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
	}

	supervisor, err := parsePidPart(parts[0])
	if err != nil || supervisor <= 0 {
		return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
	}

	worker := 0
	if len(parts) == 2 {
		worker, err = parsePidPart(parts[1])
		if err != nil {
			return pidRecord{}, fmt.Errorf("%w: %q", errInvalidPidFile, raw)
		}
	}

	return pidRecord{supervisor: supervisor, worker: worker}, nil
}

// writePidFile writes the record atomically: a temp file in the same directory
// is synced, chmodded to 0644 and renamed over path.
func writePidFile(path string, rec pidRecord) error {
	if path == "" {
		return errors.New("pid file path is empty")
	}

	if rec.supervisor <= 0 || rec.worker < 0 {
		return fmt.Errorf("invalid pid record: supervisor[%d] worker[%d]", rec.supervisor, rec.worker)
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

	if _, err := file.WriteString(fmt.Sprintf("%d-0", pid)); err != nil {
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
		debug.Warn("remove pid file[%s] error: %s", path, err)
	}
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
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

func (rec pidRecord) livePids() []int {
	pids := rec.pids()
	live := make([]int, 0, len(pids))
	for _, pid := range pids {
		if isProcessAlive(pid) {
			live = append(live, pid)
		}
	}

	return live
}

func (rec pidRecord) alive() bool {
	return isProcessAlive(rec.supervisor) || isProcessAlive(rec.worker)
}

func (rec pidRecord) allAlive() bool {
	return isProcessAlive(rec.supervisor) && isProcessAlive(rec.worker)
}
