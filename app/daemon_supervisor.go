package app

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kovey/cli-go/gui"
	"github.com/kovey/debug-go/debug"
)

const (
	defaultRestartInitial  = time.Second
	defaultRestartMax      = 30 * time.Second
	defaultHealthyUptime   = 60 * time.Second
	defaultShutdownTimeout = 25 * time.Second
)

var errPidFileWrite = errors.New("write pid file failure")

// daemonSupervisor owns the daemon background lifecycle: it holds the pid
// file, starts the worker, restarts it with exponential backoff and stops it
// gracefully (or with SIGKILL after shutdownTimeout).
type daemonSupervisor struct {
	d               *Daemon
	restartInitial  time.Duration
	restartMax      time.Duration
	healthyUptime   time.Duration
	shutdownTimeout time.Duration
	workerDone      chan error
	startedAt       time.Time
	restartTimer    *time.Timer
	backoff         time.Duration
	state           DaemonState
	statePath       string
}

func newDaemonSupervisor(d *Daemon) *daemonSupervisor {
	return &daemonSupervisor{
		d:               d,
		restartInitial:  defaultRestartInitial,
		restartMax:      defaultRestartMax,
		healthyUptime:   defaultHealthyUptime,
		shutdownTimeout: defaultShutdownTimeout,
	}
}

// nextBackoff doubles current and caps it at max. Non-positive input restarts
// from the default initial backoff.
func nextBackoff(current, max time.Duration) time.Duration {
	if current <= 0 {
		return defaultRestartInitial
	}

	next := current * 2
	if next > max {
		return max
	}

	return next
}

// backoffAfterExit returns the delay to wait before restarting a worker that
// ran for uptime. A worker that ran at least healthy resets to initial; a
// non-positive current (no previous restart) also starts from initial.
func backoffAfterExit(current, uptime, healthy, initial, max time.Duration) time.Duration {
	if uptime >= healthy || current <= 0 {
		return initial
	}

	return nextBackoff(current, max)
}

func (s *daemonSupervisor) run() error {
	d := s.d
	if err := acquirePidFile(d.pidFile, d.pid); err != nil {
		debug.Erro("app[%s] acquire pid file[%s] error: %s", d.name, d.pidFile, err)
		gui.PrintlnFailure("app[%s] started", d.name)
		return err
	}

	s.statePath = daemonStatePath(d.pidFile)
	s.initState()

	defer func() {
		s.clearRestartTimer()
		s.stopWorker()
		removePidFileIfOwned(d.pidFile, d.pid)
		removeDaemonStateIfOwned(s.statePath, d.pid)
	}()

	signal.Notify(d.sig, os.Interrupt, syscall.SIGTERM, syscall.SIGUSR1, syscall.SIGUSR2)
	defer signal.Stop(d.sig)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	if err := s.startWorker(); err != nil {
		debug.Erro("app[%s] start worker error: %s", d.name, err)
		if errors.Is(err, errPidFileWrite) {
			return err
		}
		s.scheduleRestart(backoffAfterExit(0, 0, s.healthyUptime, s.restartInitial, s.restartMax))
	}

	return s.loop(ticker)
}

func (s *daemonSupervisor) loop(ticker *time.Ticker) error {
	d := s.d
	for {
		var restartC <-chan time.Time
		if s.restartTimer != nil {
			restartC = s.restartTimer.C
		}

		select {
		case <-d.ctx.Done():
			return d.getChildRunErr()
		case now := <-ticker.C:
			loadEnv(now)
		case sig := <-d.sig:
			if s.handleSignal(sig) {
				return nil
			}
		case err := <-s.workerDone:
			s.onWorkerExit(err)
		case <-restartC:
			s.clearRestartTimer()
			if err := s.startWorker(); err != nil {
				return s.handleRestartError(err)
			}
		}
	}
}

func (s *daemonSupervisor) handleRestartError(err error) error {
	debug.Erro("app[%s] restart worker error: %s", s.d.name, err)
	if errors.Is(err, errPidFileWrite) {
		return err
	}

	delay := backoffAfterExit(s.backoff, 0, s.healthyUptime, s.restartInitial, s.restartMax)
	s.scheduleRestart(delay)
	return nil
}

func (s *daemonSupervisor) initState() {
	s.state = DaemonState{
		AppName:       s.d.name,
		SupervisorPid: s.d.pid,
		RestartCount:  0,
	}
	s.persistState()
}

func (s *daemonSupervisor) persistState() {
	if s.statePath == "" {
		return
	}

	if err := writeDaemonState(s.statePath, &s.state); err != nil {
		debug.Warn("app[%s] write daemon state[%s] error: %s", s.d.name, s.statePath, err)
	}
}

func (s *daemonSupervisor) startWorker() error {
	d := s.d
	cmd, err := d.startChildProcess()
	if err != nil {
		s.state.WorkerPid = 0
		s.persistState()
		return err
	}

	pid := cmd.Process.Pid
	if err := writePidFile(d.pidFile, pidRecord{supervisor: d.pid, worker: pid}); err != nil {
		_ = signalProcess(pid, syscall.SIGKILL, true)
		d.setChildPid(0)
		s.state.WorkerPid = 0
		s.persistState()
		return fmt.Errorf("%w: %s", errPidFileWrite, err)
	}

	done := make(chan error, 1)
	s.workerDone = done
	s.startedAt = time.Now()
	s.state.WorkerPid = pid
	s.state.LastStartedAt = s.startedAt.UTC()
	s.persistState()
	go func() {
		done <- cmd.Wait()
	}()

	debug.Info("app[%s] worker[%d] started", d.name, pid)
	return nil
}

func (s *daemonSupervisor) onWorkerExit(exitErr error) {
	d := s.d
	if exitErr != nil {
		debug.Erro("app[%s] worker exited: %s", d.name, exitErr)
	} else {
		debug.Warn("app[%s] worker exited unexpectedly", d.name)
	}

	s.workerDone = nil
	d.setChildPid(0)
	if err := writePidFile(d.pidFile, pidRecord{supervisor: d.pid}); err != nil {
		debug.Erro("app[%s] update pid file[%s] error: %s", d.name, d.pidFile, err)
	}

	s.state.WorkerPid = 0
	s.state.RestartCount++
	s.state.LastExitAt = time.Now().UTC()
	if exitErr == nil {
		s.state.LastExitError = "worker exited cleanly"
	} else {
		s.state.LastExitError = exitErr.Error()
	}
	s.persistState()

	uptime := time.Since(s.startedAt)
	delay := backoffAfterExit(s.backoff, uptime, s.healthyUptime, s.restartInitial, s.restartMax)
	s.scheduleRestart(delay)
}

func (s *daemonSupervisor) scheduleRestart(delay time.Duration) {
	s.backoff = delay
	s.clearRestartTimer()
	debug.Warn("app[%s] restart worker after %s", s.d.name, delay)
	s.restartTimer = time.NewTimer(delay)
}

func (s *daemonSupervisor) clearRestartTimer() {
	if s.restartTimer == nil {
		return
	}

	if !s.restartTimer.Stop() {
		select {
		case <-s.restartTimer.C:
		default:
		}
	}
	s.restartTimer = nil
}

func (s *daemonSupervisor) stopWorker() {
	defer s.markWorkerStopped()
	s.clearRestartTimer()
	done := s.workerDone
	pid := s.d.getChildPid()
	s.workerDone = nil
	if pid <= 0 || !isProcessAlive(pid) {
		s.d.setChildPid(0)
		return
	}

	if err := signalProcess(pid, syscall.SIGTERM, true); err != nil {
		debug.Warn("app[%s] SIGTERM worker[%d] error: %s", s.d.name, pid, err)
	}

	if done != nil && waitChan(done, s.shutdownTimeout) {
		s.d.setChildPid(0)
		return
	}

	debug.Warn("app[%s] worker[%d] not stopped in %s, sending SIGKILL", s.d.name, pid, s.shutdownTimeout)
	if err := signalProcess(pid, syscall.SIGKILL, true); err != nil {
		debug.Erro("app[%s] SIGKILL worker[%d] error: %s", s.d.name, pid, err)
	}

	if done != nil {
		waitChan(done, time.Second)
	}
	s.d.setChildPid(0)
}

func (s *daemonSupervisor) markWorkerStopped() {
	if s.state.WorkerPid == 0 {
		return
	}

	s.state.WorkerPid = 0
	s.persistState()
}

func (s *daemonSupervisor) handleSignal(sig os.Signal) bool {
	if isTerminateSignal(sig) {
		s.d.term()
		return true
	}

	switch sig {
	case syscall.SIGUSR1:
		s.forwardOrReload(syscall.SIGUSR1)
	case syscall.SIGUSR2:
		s.forwardOrReload(syscall.SIGUSR2)
	}

	return false
}

func (s *daemonSupervisor) forwardOrReload(sig syscall.Signal) {
	pid := s.d.getChildPid()
	if pid > 0 {
		if err := signalProcess(pid, sig, false); err != nil {
			debug.Erro("app[%s] signal[%s] to worker[%d] error: %s", s.d.name, sig, pid, err)
		}
		return
	}

	if sig == syscall.SIGUSR1 {
		s.d.reloadServ()
	}
}
