package app

import (
	"os"
	"time"
)

// watchParent monitors the parent process of a background daemon worker. When
// the parent pid changes (the supervisor disappeared), the worker records
// ErrAppParentExited and cancels its context so it can exit gracefully.
func (d *Daemon) watchParent() {
	if !d.isBackground || d.ctx == nil {
		return
	}

	parentFn := d.parentPID
	if parentFn == nil {
		parentFn = os.Getppid
	}

	parent := parentFn()
	if parent <= 0 {
		return
	}

	ticker := time.NewTicker(d.parentPollInterval())
	defer ticker.Stop()

	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			if current := parentFn(); current != parent {
				d.logWarn("app[%s] parent pid changed from %d to %d, exiting", d.name, parent, current)
				d.setChildRunErr(ErrAppParentExited)
				d.term()
				return
			}
		}
	}
}
