package app

import (
	"errors"
	"time"

	"github.com/kovey/debug-go/run"
)

func (d *Daemon) invokeWithBackoff(backoff *time.Duration, maxBackoff time.Duration, call func(a AppInterface)) (callErr error) {
	defer func() {
		if err := recover(); err != nil {
			run.Panic(err)
			timer := time.NewTimer(*backoff)
			select {
			case <-timer.C:
			case <-d.ctx.Done():
				timer.Stop()
			}
			*backoff *= 2
			if *backoff > maxBackoff {
				*backoff = maxBackoff
			}
			callErr = errors.New("panic error")
			return
		}

		*backoff = 5 * time.Second
	}()

	call(d)
	return callErr
}

func (d *Daemon) runChildLoop(call func(a AppInterface)) {
	defer d.wait.Done()
	defer d.childWG.Done()
	backoff := 5 * time.Second
	maxBackoff := 60 * time.Second
	for {
		select {
		case <-d.ctx.Done():
			return
		default:
		}
		if err := d.invokeWithBackoff(&backoff, maxBackoff, call); err == nil {
			return
		}
	}
}

func (d *Daemon) RunChild(call func(a AppInterface)) {
	d.wait.Add(1)
	d.childWG.Add(1)
	go d.runChildLoop(call)
}
