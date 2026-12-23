package app

import (
	"time"

	"github.com/kovey/debug-go/debug"
)

// HealthInterface is an optional interface a service may implement to report
// liveness. Returning a non-nil error marks the service unhealthy.
type HealthInterface interface {
	Health(a AppInterface) error
}

// ReadyInterface is an optional interface a service may implement to report
// readiness. Returning a non-nil error means the service is not ready yet.
type ReadyInterface interface {
	Ready(a AppInterface) error
}

// ServiceStatus is a thread-safe snapshot of the latest readiness and health
// callback results observed by the daemon.
type ServiceStatus struct {
	Ready           bool
	Healthy         bool
	LastReadyError  string
	LastHealthError string
	CheckedAt       time.Time
}

var (
	daemonHealthCheckInterval    = 5 * time.Second
	daemonHealthFailureThreshold = 3
)

// ServiceStatus returns a snapshot of the latest readiness and health state.
// It never panics, even when no service is attached.
func (d *Daemon) ServiceStatus() ServiceStatus {
	d.healthMu.RLock()
	defer d.healthMu.RUnlock()

	return d.status
}

// checkReady runs the optional Ready callback. Failures are recorded and
// retried on later checks; they never abort the service lifecycle.
func (d *Daemon) checkReady() {
	serv := d.serv
	if serv == nil {
		return
	}

	ready, ok := serv.(ReadyInterface)
	if !ok {
		return
	}

	err := ready.Ready(d)
	d.healthMu.Lock()
	wasReady := d.status.Ready
	d.status.CheckedAt = time.Now()
	if err == nil {
		d.status.Ready = true
		d.status.LastReadyError = ""
	} else {
		d.status.Ready = false
		d.status.LastReadyError = err.Error()
	}
	d.healthMu.Unlock()

	if err == nil {
		if !wasReady {
			debug.Info("app[%s] service ready", d.name)
		}
		return
	}

	debug.Warn("app[%s] service ready check error: %s", d.name, err)
}

// checkHealth runs the optional Health callback. It reports true when the
// consecutive failure threshold was reached and the daemon must exit.
func (d *Daemon) checkHealth() bool {
	serv := d.serv
	if serv == nil {
		return false
	}

	health, ok := serv.(HealthInterface)
	if !ok {
		return false
	}

	err := health.Health(d)
	d.healthMu.Lock()
	d.status.CheckedAt = time.Now()
	if err == nil {
		d.status.Healthy = true
		d.status.LastHealthError = ""
		d.healthFails = 0
	} else {
		d.status.Healthy = false
		d.status.LastHealthError = err.Error()
		d.healthFails++
	}
	fails := d.healthFails
	d.healthMu.Unlock()

	if err == nil {
		return false
	}

	if fails < daemonHealthFailureThreshold {
		debug.Warn("app[%s] service health check error(%d/%d): %s", d.name, fails, daemonHealthFailureThreshold, err)
		return false
	}

	debug.Erro("app[%s] service unhealthy after %d failed checks: %s", d.name, fails, err)
	d.setChildRunErr(Err_App_Unhealthy)
	d.term()
	return true
}

func (d *Daemon) checkServiceCallbacks() bool {
	d.checkReady()
	return d.checkHealth()
}
