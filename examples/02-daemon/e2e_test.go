//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type daemonStateFile struct {
	SchemaVersion   int       `json:"schema_version"`
	Status          string    `json:"status"`
	Ready           bool      `json:"ready"`
	Healthy         bool      `json:"healthy"`
	SupervisorPid   int       `json:"supervisor_pid"`
	WorkerPid       int       `json:"worker_pid"`
	LastHeartbeatAt time.Time `json:"last_heartbeat_at"`
}

func exampleSourceDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if ok {
		dir := filepath.Dir(file)
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve example source dir: %v", err)
	}
	return dir
}

func runExampleBinary(t *testing.T, bin, dir, logName string, timeout time.Duration, args ...string) (string, error) {
	t.Helper()
	logPath := filepath.Join(dir, logName+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("open log file: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	runErr := cmd.Run()
	_ = logFile.Close()

	output, _ := os.ReadFile(logPath)
	if ctx.Err() == context.DeadlineExceeded {
		return string(output), fmt.Errorf("command %v timed out after %s", args, timeout)
	}
	return string(output), runErr
}

func readDaemonPids(path string) (int, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	raw := strings.TrimSpace(string(data))
	parts := strings.Split(raw, "-")
	if len(parts) != 4 {
		return 0, 0, fmt.Errorf("pid record %q must have 4 segments", raw)
	}
	supervisor, err := strconv.Atoi(parts[0])
	if err != nil || supervisor <= 0 {
		return 0, 0, fmt.Errorf("invalid supervisor pid in %q", raw)
	}
	worker, err := strconv.Atoi(parts[1])
	if err != nil || worker <= 0 {
		return 0, 0, fmt.Errorf("invalid worker pid in %q", raw)
	}
	supervisorSid, err := strconv.Atoi(parts[2])
	if err != nil || supervisorSid <= 0 {
		return 0, 0, fmt.Errorf("invalid supervisor sid in %q", raw)
	}
	workerSid, err := strconv.Atoi(parts[3])
	if err != nil || workerSid <= 0 {
		return 0, 0, fmt.Errorf("invalid worker sid in %q", raw)
	}
	return supervisor, worker, nil
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func forceKillPids(pids ...int) {
	seen := make(map[int]bool, len(pids))
	for _, pid := range pids {
		if pid <= 0 || seen[pid] {
			continue
		}
		seen[pid] = true
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

func waitDaemonReady(t *testing.T, pidFile, stateFile string, timeout time.Duration, startOutput string) ([]int, daemonStateFile) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for {
		supervisor, worker, pidErr := readDaemonPids(pidFile)
		if pidErr == nil && processAlive(supervisor) && processAlive(worker) {
			data, readErr := os.ReadFile(stateFile)
			if readErr == nil {
				var state daemonStateFile
				if json.Unmarshal(data, &state) == nil && state.SchemaVersion == 2 && state.Ready &&
					state.SupervisorPid == supervisor && state.WorkerPid == worker {
					return []int{supervisor, worker}, state
				}
				last = fmt.Sprintf("state not ready: %s", string(data))
			} else {
				last = fmt.Sprintf("read state: %v", readErr)
			}
		} else if pidErr != nil {
			last = fmt.Sprintf("read pid file: %v", pidErr)
		} else {
			last = fmt.Sprintf("processes not alive: supervisor=%d worker=%d", supervisor, worker)
		}

		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for daemon readiness: %s\nstart output:\n%s", last, startOutput)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func waitDaemonStopped(t *testing.T, pidFile, stateFile string, pids []int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_, pidErr := os.Stat(pidFile)
		_, stateErr := os.Stat(stateFile)
		alive := make([]int, 0, len(pids))
		for _, pid := range pids {
			if processAlive(pid) {
				alive = append(alive, pid)
			}
		}

		pidGone := errors.Is(pidErr, os.ErrNotExist)
		stateGone := errors.Is(stateErr, os.ErrNotExist)
		if pidGone && stateGone && len(alive) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon cleanup incomplete: pidFileGone=%v stateFileGone=%v alive=%v",
				pidGone, stateGone, alive)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestDaemonBinaryE2E(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("daemon binary e2e test requires unix signals")
	}

	srcDir := exampleSourceDir(t)
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "mydaemon")

	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = srcDir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build example binary: %v\n%s", err, out)
	}

	workDir := t.TempDir()
	pidFile := filepath.Join(workDir, "mydaemon.run.pid")
	stateFile := pidFile + ".state.json"

	var pids []int
	t.Cleanup(func() {
		forceKillPids(pids...)
		if supervisor, worker, err := readDaemonPids(pidFile); err == nil {
			forceKillPids(supervisor, worker)
		}
	})

	startOut, err := runExampleBinary(t, bin, workDir, "start", 20*time.Second, "start", "--daemon")
	if err != nil {
		t.Fatalf("start --daemon failed: %v\n%s", err, startOut)
	}

	readyPids, state := waitDaemonReady(t, pidFile, stateFile, 5*time.Second, startOut)
	pids = readyPids
	if state.LastHeartbeatAt.IsZero() {
		t.Fatalf("state last_heartbeat_at is zero: %+v", state)
	}

	reloadOut, err := runExampleBinary(t, bin, workDir, "reload", 20*time.Second, "reload")
	if err != nil {
		t.Fatalf("reload failed: %v\n%s", err, reloadOut)
	}

	stopOut, err := runExampleBinary(t, bin, workDir, "stop", 20*time.Second, "stop")
	if err != nil {
		t.Fatalf("stop failed: %v\n%s", err, stopOut)
	}
	waitDaemonStopped(t, pidFile, stateFile, pids, 5*time.Second)
}
