package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const daemonStateSchemaVersion = 2

// DaemonState is the persisted runtime state of a daemon supervisor.
type DaemonState struct {
	SchemaVersion   int       `json:"schema_version"`
	AppName         string    `json:"app_name"`
	SupervisorPid   int       `json:"supervisor_pid"`
	WorkerPid       int       `json:"worker_pid"`
	Status          string    `json:"status"`
	Ready           bool      `json:"ready"`
	Healthy         bool      `json:"healthy"`
	RestartCount    uint64    `json:"restart_count"`
	LastReadyError  string    `json:"last_ready_error,omitempty"`
	LastHealthError string    `json:"last_health_error,omitempty"`
	LastExitError   string    `json:"last_exit_error,omitempty"`
	LastExitAt      time.Time `json:"last_exit_at,omitempty"`
	LastStartedAt   time.Time `json:"last_started_at,omitempty"`
	LastHeartbeatAt time.Time `json:"last_heartbeat_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func daemonStatePath(pidFile string) string {
	return pidFile + ".state.json"
}

func writeDaemonState(path string, state *DaemonState) error {
	if path == "" {
		return errors.New("daemon state path is empty")
	}

	if state == nil {
		return errors.New("daemon state is nil")
	}

	state.SchemaVersion = daemonStateSchemaVersion
	state.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}

	tmpName := tmp.Name()
	if err := writeTempPidFile(tmp, string(data)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	return nil
}

// LoadDaemonState reads and validates the daemon state file next to pidFile.
func LoadDaemonState(pidFile string) (*DaemonState, error) {
	if pidFile == "" {
		return nil, errors.New("pid file path is empty")
	}

	data, err := os.ReadFile(daemonStatePath(pidFile))
	if err != nil {
		return nil, err
	}

	var state DaemonState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parse daemon state: %w", err)
	}

	if state.SchemaVersion < 0 || state.SchemaVersion > daemonStateSchemaVersion {
		return nil, fmt.Errorf("unsupported daemon state schema_version[%d]", state.SchemaVersion)
	}

	if state.SupervisorPid <= 0 {
		return nil, fmt.Errorf("invalid daemon state: supervisor_pid[%d]", state.SupervisorPid)
	}

	return &state, nil
}

// State reads the daemon state file associated with this daemon's pid file.
func (d *Daemon) State() (*DaemonState, error) {
	return LoadDaemonState(d.resolvePidFile())
}

// removeDaemonStateIfOwned removes the state file at path only when it parses
// and its supervisor pid equals owner.
func removeDaemonStateIfOwned(path string, owner int) {
	if path == "" || owner <= 0 {
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			defaultLogger.Warn("read daemon state[%s] error: %s", path, err)
		}
		return
	}

	var state DaemonState
	if err := json.Unmarshal(data, &state); err != nil {
		defaultLogger.Warn("parse daemon state[%s] error: %s", path, err)
		return
	}

	if state.SupervisorPid != owner {
		return
	}

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		defaultLogger.Warn("remove daemon state[%s] error: %s", path, err)
	}
}
