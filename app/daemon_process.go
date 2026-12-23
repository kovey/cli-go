package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/kovey/cli-go/env"
	"github.com/kovey/cli-go/gui"
	"github.com/kovey/cli-go/util"
	"github.com/kovey/debug-go/debug"
	"github.com/kovey/debug-go/run"
)

const (
	daemonStartTicker   = 100 * time.Millisecond
	daemonStartDotTicks = 10
)

var (
	daemonStartTimeout  = 10 * time.Second
	daemonStartKillWait = 500 * time.Millisecond
)

func applyDebugEnv() {
	if level, err := env.Get(env.DEBUG_LEVEL); err == nil && len(level) > 0 {
		debug.SetLevel(debug.DebugType(level))
	}

	if line, err := env.GetInt(env.DEBUG_SHOW_FILE); err == nil {
		debug.SetFileLine(debug.FileLine(line))
	}
}

func daemonStartPrecheck(name, pidFile string) error {
	if util.IsRunWithGoRunCmd() {
		return errors.New("daemon is unsupport when app run with go run command")
	}

	if len(pidFile) == 0 {
		return nil
	}

	rec, err := readPidFile(pidFile)
	if err != nil {
		return daemonPrecheckReadError(name, pidFile, err)
	}

	if rec.alive() {
		return fmt.Errorf("app[%s] is running", name)
	}

	if err := removePidPath(pidFile); err != nil {
		return err
	}

	debug.Warn("app[%s] removed stale pid file[%s]", name, pidFile)
	return nil
}

func daemonPrecheckReadError(name, pidFile string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if !errors.Is(err, errInvalidPidFile) {
		return err
	}

	if err := removePidPath(pidFile); err != nil {
		return err
	}

	debug.Warn("app[%s] removed corrupt pid file[%s]", name, pidFile)
	return nil
}

func (d *Daemon) runService() {
	defer d.wait.Done()
	defer d.term()
	defer d.serv.AsyncLogClose(d)
	defer func() {
		err := recover()
		debug.Info("app[%s] total run time: [%s]", d.name, GetFormatRunTime())
		if !run.Panic(err) {
			return
		}

		d.setChildRunErr(Err_App_Run)
		d.serv.Panic(d)
	}()

	startTime = time.Now()
	applyDebugEnv()
	d.serv.AsyncLog(d)

	if err := d.serv.Init(d); err != nil {
		debug.Erro("run app[%s] init error: %s", d.name, err)
		d.setChildRunErr(Err_App_Init)
		return
	}

	d.checkReady()

	if err := d.serv.Run(d); err != nil {
		if d.showUsage {
			d.serv.Usage()
		}

		d.setChildRunErr(err)
		debug.Erro("run app[%s] error: %s", d.name, err)
	}
}

func (d *Daemon) runApp() error {
	d.wait.Add(1)
	go d.runService()
	if d.isBackground {
		d.wait.Add(1)
		go func() {
			defer d.wait.Done()
			d.watchParent()
		}()
	}

	d.listen()
	d.wait.Wait()
	return d.getChildRunErr()
}

func (d *Daemon) startDaemon() error {
	if err := daemonStartPrecheck(d.name, d.resolvePidFile()); err != nil {
		debug.Erro(err.Error())
		gui.PrintlnFailure("app[%s] started", d.name)
		return err
	}

	if err := d.doRun(); err != nil {
		debug.Erro("run background process error: %s", err)
		gui.PrintlnFailure("app[%s] started", d.name)
		return err
	}

	return d.waitDaemonStarted()
}

func (d *Daemon) waitDaemonStarted() error {
	cmd := d.getCmd()
	if cmd == nil {
		return fmt.Errorf("app[%s] start process missing", d.name)
	}

	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
	}()

	ticker := time.NewTicker(daemonStartTicker)
	defer ticker.Stop()
	timeout := time.NewTimer(daemonStartTimeout)
	defer timeout.Stop()

	fmt.Print("starting.")
	ticks := 0
	for {
		select {
		case err := <-exited:
			return d.daemonStartError(err)
		case <-timeout.C:
			return d.daemonStartTimeoutError(cmd, exited)
		case <-ticker.C:
			ticks++
			if ticks%daemonStartDotTicks == 0 {
				fmt.Print(".")
			}

			rec, err := readPidFile(d.resolvePidFile())
			if err != nil || !rec.allAlive() {
				continue
			}

			fmt.Println(".")
			gui.PrintlnOk("pid[%d] of app[%s] started", rec.supervisor, d.name)
			return nil
		}
	}
}

func (d *Daemon) daemonStartTimeoutError(cmd *exec.Cmd, exited <-chan error) error {
	d.cleanupStartTimeout(cmd, exited)
	gui.PrintlnFailure("app[%s] started", d.name)
	return fmt.Errorf("app[%s] start timeout after %s", d.name, daemonStartTimeout)
}

func (d *Daemon) cleanupStartTimeout(cmd *exec.Cmd, exited <-chan error) {
	pid := cmd.Process.Pid
	pidFile := d.resolvePidFile()
	rec, _ := readPidFile(pidFile)
	if err := signalProcess(pid, syscall.SIGTERM, true); err != nil {
		debug.Warn("app[%s] SIGTERM start process[%d] error: %s", d.name, pid, err)
	}

	if !waitChan(exited, daemonStartKillWait) {
		for _, livePid := range rec.livePids() {
			if livePid == pid {
				continue
			}

			if err := signalProcess(livePid, syscall.SIGKILL, true); err != nil {
				debug.Warn("app[%s] SIGKILL worker[%d] error: %s", d.name, livePid, err)
			}
		}

		if err := signalProcess(pid, syscall.SIGKILL, true); err != nil {
			debug.Warn("app[%s] SIGKILL start process[%d] error: %s", d.name, pid, err)
		}

		waitChan(exited, daemonStartKillWait)
	}

	removePidFileIfOwned(pidFile, rec.supervisor)
}

func waitChan(ch <-chan error, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}

func (d *Daemon) daemonStartError(err error) error {
	gui.PrintlnFailure("app[%s] started", d.name)
	if err == nil {
		return fmt.Errorf("app[%s] exited immediately", d.name)
	}

	return err
}

func (d *Daemon) startChildProcess() (*exec.Cmd, error) {
	childEnv := append(os.Environ(), fmt.Sprintf("%s=%t", Ko_Cli_Daemon_Background, true))
	cmd := &exec.Cmd{
		Path:        util.ExecFilePath(),
		Args:        d.args,
		SysProcAttr: &syscall.SysProcAttr{Setsid: true},
		Env:         childEnv,
		Dir:         util.CurrentDir(),
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	d.setCmd(cmd)
	d.setChildPid(cmd.Process.Pid)
	return cmd, nil
}

func (d *Daemon) doRun() error {
	_, err := d.startChildProcess()
	return err
}

func (d *Daemon) runWithDaemon(commands ...string) error {
	if f := commandLine.Get(append(commands, Ko_Command_Daemon)...); f == nil || !f.has {
		err := d.runApp()
		if d.isBackground && err != nil {
			os.Exit(1)
		}
		return err
	}

	d.pidFile = d.serv.PidFile(d)
	if !d.isBackground {
		return d.startDaemon()
	}

	return newDaemonSupervisor(d).run()
}

func (d *Daemon) listen() {
	signal.Notify(d.sig, os.Interrupt, syscall.SIGTERM, syscall.SIGUSR2, syscall.SIGUSR1)
	defer signal.Stop(d.sig)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	healthTicker := time.NewTicker(daemonHealthCheckInterval)
	defer healthTicker.Stop()

	for {
		select {
		case <-d.ctx.Done():
			return
		case now := <-ticker.C:
			loadEnv(now)
		case <-healthTicker.C:
			if d.checkServiceCallbacks() {
				return
			}
		case s := <-d.sig:
			if d.handleWorkerSignal(s) {
				return
			}
		}
	}
}

func (d *Daemon) handleWorkerSignal(s os.Signal) bool {
	if isTerminateSignal(s) {
		d.term()
		return true
	}

	switch s {
	case syscall.SIGUSR1:
		d.reloadServ()
	case syscall.SIGUSR2:
	default:
		return false
	}

	return false
}

func isTerminateSignal(s os.Signal) bool {
	return s == os.Interrupt || s == syscall.SIGTERM
}

func (d *Daemon) reloadServ() {
	if d.serv == nil {
		return
	}

	if err := d.serv.Reload(d); err != nil {
		debug.Erro("app[%s] reload failure, error: %s", d.name, err)
		gui.PrintlnFailure("app[%s] reloaded", d.name)
		return
	}

	gui.PrintlnOk("app[%s] reloaded", d.name)
}
