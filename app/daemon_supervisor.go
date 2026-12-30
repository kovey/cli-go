package app

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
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
	d                 *Daemon
	restartInitial    time.Duration
	restartMax        time.Duration
	restartJitter     float64
	healthyUptime     time.Duration
	shutdownTimeout   time.Duration
	policy            RestartPolicy
	maxRestarts       int
	restartWindow     time.Duration
	restartTimes      []time.Time
	jitterRand        func() float64
	workerDone        chan error
	startedAt         time.Time
	restartTimer      *time.Timer
	backoff           time.Duration
	state             DaemonState
	statePath         string
	controlMsg        chan controlMessage
	control           *controlServer
	lastHeartbeat     time.Time
	heartbeatTimedOut bool
	pendingExitReason string
	keepState         bool
	stopErr           error
}

func newDaemonSupervisor(d *Daemon) *daemonSupervisor {
	return &daemonSupervisor{
		d:               d,
		restartInitial:  d.restartInitial(),
		restartMax:      d.restartMax(),
		restartJitter:   d.restartJitter(),
		healthyUptime:   d.healthyUptime(),
		shutdownTimeout: d.shutdownTimeout(),
		policy:          d.restartPolicy(),
		maxRestarts:     d.restartMaxCount(),
		restartWindow:   d.restartWindow(),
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
		d.logError("app[%s] acquire pid file[%s] error: %s", d.name, d.pidFile, err)
		d.printlnFailure("app[%s] started", d.name)
		return err
	}

	s.statePath = daemonStatePath(d.pidFile)
	s.initState()
	s.startControl()

	defer func() {
		s.clearRestartTimer()
		s.stopWorker()
		s.stopControl()
		removePidFileIfOwned(d.pidFile, d.pid)
		if !s.keepState {
			removeDaemonStateIfOwned(s.statePath, d.pid)
		}
	}()

	signal.Notify(d.sig, os.Interrupt, syscall.SIGTERM, syscall.SIGUSR1, syscall.SIGUSR2)
	defer signal.Stop(d.sig)
	ticker := time.NewTicker(d.envReloadInterval())
	defer ticker.Stop()
	hbTicker := time.NewTicker(d.heartbeatInterval())
	defer hbTicker.Stop()

	if err := s.startWorker(); err != nil {
		d.logError("app[%s] start worker error: %s", d.name, err)
		if errors.Is(err, errPidFileWrite) {
			return err
		}
		s.scheduleRestart(s.restartDelay(0, 0))
	}

	return s.loop(ticker, hbTicker)
}

func (s *daemonSupervisor) loop(ticker, hbTicker *time.Ticker) error {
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
			if s.onWorkerExit(err) {
				return s.stopErr
			}
		case msg := <-s.controlMsg:
			s.handleControlMessage(msg)
		case <-hbTicker.C:
			s.checkHeartbeat()
		case <-restartC:
			s.clearRestartTimer()
			if err := s.startWorker(); err != nil {
				return s.handleRestartError(err)
			}
		}
	}
}

func (s *daemonSupervisor) handleRestartError(err error) error {
	s.d.logError("app[%s] restart worker error: %s", s.d.name, err)
	if errors.Is(err, errPidFileWrite) {
		return err
	}

	s.scheduleRestart(s.restartDelay(s.backoff, 0))
	return nil
}

func (s *daemonSupervisor) initState() {
	s.state = DaemonState{
		SchemaVersion: daemonStateSchemaVersion,
		AppName:       s.d.name,
		SupervisorPid: s.d.pid,
		Status:        "starting",
		Ready:         false,
		Healthy:       false,
		RestartCount:  0,
	}
	s.persistState()
}

func (s *daemonSupervisor) persistState() {
	if s.statePath == "" {
		return
	}

	if err := writeDaemonState(s.statePath, &s.state); err != nil {
		s.d.logWarn("app[%s] write daemon state[%s] error: %s", s.d.name, s.statePath, err)
	}
}

func (s *daemonSupervisor) startWorker() error {
	d := s.d
	cmd, err := d.startChildProcess()
	if err != nil {
		s.state.Status = "backoff"
		s.state.WorkerPid = 0
		s.persistState()
		return err
	}

	pid := cmd.Process.Pid
	if err := writePidFile(d.pidFile, newPidRecord(d.pid, pid)); err != nil {
		_ = signalProcess(pid, syscall.SIGKILL, true)
		d.setChildPid(0)
		s.state.Status = "backoff"
		s.state.WorkerPid = 0
		s.persistState()
		return fmt.Errorf("%w: %s", errPidFileWrite, err)
	}

	done := make(chan error, 1)
	s.workerDone = done
	now := time.Now()
	s.startedAt = now
	s.lastHeartbeat = now
	s.heartbeatTimedOut = false
	s.pendingExitReason = ""
	s.state.Status = "running"
	s.state.WorkerPid = pid
	s.state.LastStartedAt = now.UTC()
	s.state.Ready = false
	s.state.Healthy = false
	s.state.LastReadyError = ""
	s.state.LastHealthError = ""
	s.state.LastHeartbeatAt = now.UTC()
	s.persistState()
	go func() {
		done <- cmd.Wait()
	}()

	d.logInfo("app[%s] worker[%d] started", d.name, pid)
	return nil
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
		s.d.logWarn("app[%s] SIGTERM worker[%d] error: %s", s.d.name, pid, err)
	}

	if done != nil && waitChan(done, s.shutdownTimeout) {
		s.d.setChildPid(0)
		return
	}

	s.d.logWarn("app[%s] worker[%d] not stopped in %s, sending SIGKILL", s.d.name, pid, s.shutdownTimeout)
	if err := signalProcess(pid, syscall.SIGKILL, true); err != nil {
		s.d.logError("app[%s] SIGKILL worker[%d] error: %s", s.d.name, pid, err)
	}

	if done != nil {
		waitChan(done, time.Second)
	}
	s.d.setChildPid(0)
}

func (s *daemonSupervisor) markWorkerStopped() {
	if s.keepState || s.state.Status == "stopped" || s.state.Status == "crash-loop" {
		return
	}

	s.state.Status = "stopping"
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
			s.d.logError("app[%s] signal[%s] to worker[%d] error: %s", s.d.name, sig, pid, err)
		}
		return
	}

	if sig == syscall.SIGUSR1 {
		s.d.reloadServ()
	}
}
