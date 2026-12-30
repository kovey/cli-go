package app

import (
	"fmt"
	"syscall"
	"time"
)

const controlMsgBuffer = 64

func (s *daemonSupervisor) startControl() {
	msgCh := make(chan controlMessage, controlMsgBuffer)
	srv, err := startControlServer(msgCh, s.d.logger())
	if err != nil {
		s.d.logWarn("app[%s] start control server error: %s", s.d.name, err)
		return
	}

	s.controlMsg = msgCh
	s.control = srv
	s.d.setControlSocket(srv.Path())
}

func (s *daemonSupervisor) stopControl() {
	if s.control != nil {
		s.control.Close()
		s.control = nil
	}
	s.controlMsg = nil
	s.d.setControlSocket("")
}

func (s *daemonSupervisor) handleControlMessage(msg controlMessage) {
	if msg.Pid > 0 {
		pid := s.d.getChildPid()
		if pid <= 0 || pid != msg.Pid {
			return
		}
	}

	now := time.Now()
	s.lastHeartbeat = now
	s.state.LastHeartbeatAt = now.UTC()
	switch msg.Type {
	case controlTypeStatus:
		s.applyStatusMessage(msg)
	case controlTypeExit:
		if msg.Reason != "" {
			s.pendingExitReason = msg.Reason
		}
	}
	s.persistState()
}

func (s *daemonSupervisor) applyStatusMessage(msg controlMessage) {
	prevReady := s.state.Ready
	prevHealthy := s.state.Healthy
	s.state.Ready = msg.Ready
	s.state.Healthy = msg.Healthy
	s.state.LastReadyError = msg.ReadyError
	s.state.LastHealthError = msg.HealthError

	if msg.Ready != prevReady {
		if msg.Ready {
			s.d.logInfo("app[%s] worker ready", s.d.name)
		} else {
			s.d.logWarn("app[%s] worker not ready: %s", s.d.name, msg.ReadyError)
		}
	}
	if msg.Healthy != prevHealthy {
		if msg.Healthy {
			s.d.logInfo("app[%s] worker healthy", s.d.name)
		} else {
			s.d.logWarn("app[%s] worker unhealthy: %s", s.d.name, msg.HealthError)
		}
	}
}

func (s *daemonSupervisor) checkHeartbeat() {
	if s.workerDone == nil || s.heartbeatTimedOut {
		return
	}

	pid := s.d.getChildPid()
	if pid <= 0 || !isProcessAlive(pid) {
		return
	}

	timeout := s.d.heartbeatTimeout()
	if time.Since(s.lastHeartbeat) <= timeout {
		return
	}

	s.heartbeatTimedOut = true
	s.pendingExitReason = fmt.Sprintf("worker heartbeat timeout after %s", timeout)
	s.d.logError("app[%s] worker[%d] %s, sending SIGKILL", s.d.name, pid, s.pendingExitReason)
	if err := signalProcess(pid, syscall.SIGKILL, true); err != nil {
		s.d.logWarn("app[%s] SIGKILL worker[%d] after heartbeat timeout error: %s", s.d.name, pid, err)
	}
}

// drainControlMessages processes messages already queued from the exiting
// worker so an exit reason sent just before process exit is not lost.
func (s *daemonSupervisor) drainControlMessages() {
	for {
		select {
		case msg := <-s.controlMsg:
			s.handleControlMessage(msg)
		default:
			return
		}
	}
}

func (s *daemonSupervisor) exitReason(exitErr error) string {
	if s.pendingExitReason != "" {
		return s.pendingExitReason
	}
	if exitErr == nil {
		return "worker exited cleanly"
	}

	return exitErr.Error()
}
