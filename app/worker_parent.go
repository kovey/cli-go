package app

import (
	"os"
	"time"

	"github.com/kovey/debug-go/debug"
)

var (
	workerParentPollInterval = time.Second
	getParentPid             = os.Getppid
)

// watchParent monitors the parent process of a background daemon worker. When
// the parent pid changes (the supervisor disappeared), the worker records
// Err_App_Parent_Exited and cancels its context so it can exit gracefully.
func (d *Daemon) watchParent() {
	if !d.isBackground || d.ctx == nil {
		return
	}

	parent := getParentPid()
	if parent <= 0 {
		return
	}

	ticker := time.NewTicker(workerParentPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			if current := getParentPid(); current != parent {
				debug.Warn("app[%s] parent pid changed from %d to %d, exiting", d.name, parent, current)
				d.setChildRunErr(Err_App_Parent_Exited)
				d.term()
				return
			}
		}
	}
}
