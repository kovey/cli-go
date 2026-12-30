package app

import (
	"sync"
	"time"

	"github.com/kovey/debug-go/run"
)

func (d *Daemon) runService() {
	defer d.wait.Done()
	defer d.shutdownService()
	defer d.recoverRunService()

	startTime = time.Now()
	applyDebugEnv()
	d.serv.AsyncLog(d)

	if err := d.serv.Init(d); err != nil {
		d.logError("run app[%s] init error: %s", d.name, err)
		d.setChildRunErr(Err_App_Init)
		return
	}

	d.checkReady()
	d.sendControlStatus()
	if err := d.serv.Run(d); err != nil {
		if d.showUsage {
			d.serv.Usage()
		}

		d.setChildRunErr(err)
		d.logError("run app[%s] error: %s", d.name, err)
	}
}

func (d *Daemon) recoverRunService() {
	err := recover()
	d.logInfo("app[%s] total run time: [%s]", d.name, GetFormatRunTime())
	if !run.Panic(err) {
		return
	}

	d.setChildRunErr(Err_App_Run)
	if d.serv != nil {
		d.serv.Panic(d)
	}
}

func (d *Daemon) shutdownService() {
	d.term()
	timeout := d.shutdownTimeout()
	if !waitGroupWithTimeout(&d.childWG, timeout) {
		d.logWarn("app[%s] wait child goroutines timeout after %s", d.name, timeout)
	}

	d.sendControlExit()
	d.closeControlClient()

	if d.serv != nil {
		d.serv.AsyncLogClose(d)
	}
}

func waitGroupWithTimeout(wg *sync.WaitGroup, timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	if timeout <= 0 {
		<-done
		return true
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}
