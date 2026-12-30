package app

import (
	"errors"
	"fmt"
	"math/rand"
	"time"
)

// restartDelay computes the backoff value for an exit and applies jitter.
func (s *daemonSupervisor) restartDelay(current, uptime time.Duration) time.Duration {
	base := backoffAfterExit(current, uptime, s.healthyUptime, s.restartInitial, s.restartMax)
	return s.applyJitter(base)
}

// applyJitter scales base by a bounded random factor in
// [1-jitter, 1+jitter] and clamps the result to restartMax. A non-positive
// jitter returns base unchanged so the default behavior stays deterministic.
func (s *daemonSupervisor) applyJitter(base time.Duration) time.Duration {
	jitter := s.restartJitter
	if jitter <= 0 {
		return base
	}
	if jitter > 1 {
		jitter = 1
	}

	rnd := s.jitterRand
	if rnd == nil {
		rnd = rand.Float64
	}
	r := rnd()
	if r < 0 {
		r = 0
	} else if r > 1 {
		r = 1
	}

	factor := 1 + jitter*(2*r-1)
	delay := time.Duration(float64(base) * factor)
	if delay < 0 {
		return base
	}
	if s.restartMax > 0 && delay > s.restartMax {
		return s.restartMax
	}

	return delay
}

func (s *daemonSupervisor) restartAllowedByPolicy(exitErr error) bool {
	switch s.policy {
	case RestartNever:
		return false
	case RestartOnFailure:
		if exitErr != nil {
			return true
		}

		return s.pendingExitReason != "" && s.pendingExitReason != "worker exited cleanly"
	default:
		return true
	}
}

func (s *daemonSupervisor) policyExitErr(exitErr error) error {
	if exitErr != nil {
		return exitErr
	}
	if s.pendingExitReason != "" && s.pendingExitReason != "worker exited cleanly" {
		return errors.New(s.pendingExitReason)
	}

	return nil
}

// allowRestart records a restart attempt and reports whether it is allowed by
// the configured max restarts within the sliding restart window.
func (s *daemonSupervisor) allowRestart() bool {
	return s.allowRestartAt(time.Now())
}

func (s *daemonSupervisor) allowRestartAt(now time.Time) bool {
	if s.maxRestarts <= 0 {
		return true
	}

	if s.restartWindow > 0 {
		cutoff := now.Add(-s.restartWindow)
		kept := s.restartTimes[:0]
		for _, at := range s.restartTimes {
			if at.After(cutoff) {
				kept = append(kept, at)
			}
		}
		s.restartTimes = kept
	}

	if len(s.restartTimes) >= s.maxRestarts {
		return false
	}

	s.restartTimes = append(s.restartTimes, now)
	return true
}

// onWorkerExit processes a worker exit and reports whether the supervisor must
// stop (policy disallowed restart or crash-loop detected).
func (s *daemonSupervisor) onWorkerExit(exitErr error) bool {
	d := s.d
	s.drainControlMessages()
	lastErr := s.exitReason(exitErr)
	if exitErr != nil {
		d.logError("app[%s] worker exited: %s", d.name, exitErr)
	} else {
		d.logWarn("app[%s] worker exited unexpectedly", d.name)
	}

	s.workerDone = nil
	d.setChildPid(0)
	if err := writePidFile(d.pidFile, newPidRecord(d.pid, 0)); err != nil {
		d.logError("app[%s] update pid file[%s] error: %s", d.name, d.pidFile, err)
	}

	s.state.WorkerPid = 0
	s.state.RestartCount++
	s.state.LastExitAt = time.Now().UTC()
	s.state.LastExitError = lastErr

	if !s.restartAllowedByPolicy(exitErr) {
		return s.stopByPolicy(exitErr)
	}
	if !s.allowRestart() {
		return s.stopByCrashLoop(lastErr)
	}

	s.state.Status = "backoff"
	s.persistState()
	uptime := time.Since(s.startedAt)
	s.scheduleRestart(s.restartDelay(s.backoff, uptime))
	return false
}

func (s *daemonSupervisor) stopByPolicy(exitErr error) bool {
	s.state.Status = "stopped"
	s.persistState()
	s.stopErr = s.policyExitErr(exitErr)
	if s.stopErr != nil {
		s.d.logWarn("app[%s] worker exited and policy[%s] disallows restart: %s", s.d.name, s.policy, s.stopErr)
	} else {
		s.d.logInfo("app[%s] worker exited and policy[%s] disallows restart", s.d.name, s.policy)
	}

	return true
}

func (s *daemonSupervisor) stopByCrashLoop(lastErr string) bool {
	s.keepState = true
	s.state.Status = "crash-loop"
	s.persistState()
	s.stopErr = fmt.Errorf("%w: %d restarts in %s: %s", ErrAppCrashLoop, s.maxRestarts, s.restartWindow, lastErr)
	s.d.logError("app[%s] %s", s.d.name, s.stopErr)
	return true
}

func (s *daemonSupervisor) scheduleRestart(delay time.Duration) {
	s.backoff = delay
	s.clearRestartTimer()
	s.d.logWarn("app[%s] restart worker after %s", s.d.name, delay)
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
