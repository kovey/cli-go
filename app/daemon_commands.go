package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/kovey/cli-go/gui"
	"github.com/kovey/debug-go/debug"
)

var daemonStopTimeout = 30 * time.Second

// runningPidRecord reads the current pid file, removing stale or corrupt ones.
// It reports true only when at least one recorded process is still alive.
func (d *Daemon) runningPidRecord() (pidRecord, bool) {
	pidFile := d.resolvePidFile()
	rec, err := readPidFile(pidFile)
	if err != nil {
		if errors.Is(err, errInvalidPidFile) {
			_ = removePidPath(pidFile)
		}
		return pidRecord{}, false
	}

	if !rec.alive() {
		_ = removePidPath(pidFile)
		return pidRecord{}, false
	}

	return rec, true
}

func (d *Daemon) getPid() int {
	rec, err := readPidFile(d.resolvePidFile())
	if err != nil || rec.supervisor <= 0 {
		return -1
	}

	return rec.supervisor
}

func (d *Daemon) getPidAndChildPid() []int {
	rec, err := readPidFile(d.resolvePidFile())
	if err != nil {
		return nil
	}

	pids := rec.pids()
	if len(pids) == 0 {
		return nil
	}

	return pids
}

func (d *Daemon) notRunning(command string) error {
	err := fmt.Errorf("app[%s] not running", d.name)
	debug.Erro(err.Error())
	gui.PrintlnFailure("app[%s] %s", d.name, command)
	return err
}

func (d *Daemon) _reload() error {
	rec, ok := d.runningPidRecord()
	if !ok {
		return d.notRunning("reloaded")
	}

	pid := 0
	if isProcessAlive(rec.supervisor) {
		pid = rec.supervisor
	} else if isProcessAlive(rec.worker) {
		pid = rec.worker
	}

	if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
		debug.Erro("app[%s] reloaded failure: %s", d.name, err)
		gui.PrintlnFailure("app[%s] reloaded", d.name)
		return err
	}

	return nil
}

func (d *Daemon) _stop() error {
	pidFile := d.resolvePidFile()
	rec, ok := d.runningPidRecord()
	if !ok {
		return d.notRunning("stopped")
	}

	pid := rec.supervisor
	if isProcessAlive(rec.supervisor) {
		if err := syscall.Kill(rec.supervisor, syscall.SIGTERM); err != nil {
			debug.Erro("app[%s] stopped failure: %s", d.name, err)
			gui.PrintlnFailure("pid[%d] of app[%s] stopped", rec.supervisor, d.name)
			return err
		}
	} else {
		pid = rec.worker
		if err := signalProcess(rec.worker, syscall.SIGTERM, true); err != nil {
			debug.Erro("app[%s] stopped failure: %s", d.name, err)
			gui.PrintlnFailure("pid[%d] of app[%s] stopped", pid, d.name)
			return err
		}
	}

	d.waitStopped(rec, pid, pidFile)
	gui.PrintlnOk("pid[%d] of app[%s] stopped", pid, d.name)
	return nil
}

func (d *Daemon) waitStopped(rec pidRecord, pid int, pidFile string) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(daemonStopTimeout)
	defer timeout.Stop()

	fmt.Print("stopping.")
	count := 0
	for {
		select {
		case <-ticker.C:
			count++
			if count%10 == 0 {
				fmt.Print(".")
			}
			if len(rec.livePids()) == 0 {
				fmt.Println(".")
				removePidFileIfOwned(pidFile, rec.supervisor)
				return
			}
		case <-timeout.C:
			fmt.Println(".")
			d.forceKillStopped(rec, pid, pidFile)
			return
		}
	}
}

func (d *Daemon) forceKillStopped(rec pidRecord, pid int, pidFile string) {
	debug.Warn("app[%s] pid[%d] not responding to SIGTERM, sending SIGKILL", d.name, pid)
	for _, livePid := range rec.livePids() {
		if err := signalProcess(livePid, syscall.SIGKILL, true); err != nil {
			debug.Erro("app[%s] pid[%d] SIGKILL failure: %s", d.name, livePid, err)
		}
	}

	if waitPidsGone(rec, time.Second) {
		removePidFileIfOwned(pidFile, rec.supervisor)
		return
	}

	debug.Warn("app[%s] pids still alive after SIGKILL", d.name)
}

func waitPidsGone(rec pidRecord, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if len(rec.livePids()) == 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (d *Daemon) _restart() error {
	if err := d._stop(); err != nil {
		debug.Erro(err.Error())
	}

	if len(d.args) > 1 {
		d.args[1] = Ko_Command_Start
	}
	return d.runWithDaemon(Ko_Command_Restart)
}

func (d *Daemon) _kill() error {
	pidFile := d.resolvePidFile()
	rec, ok := d.runningPidRecord()
	if !ok {
		return d.notRunning("killed")
	}

	var errs []string
	for _, pid := range rec.livePids() {
		if err := signalProcess(pid, syscall.SIGKILL, true); err != nil {
			debug.Erro("pid[%d] of app[%s] killed failure", pid, d.name)
			errs = append(errs, fmt.Sprintf("pid[%d]: %s", pid, err.Error()))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("kill errors: %s", strings.Join(errs, "; "))
	}

	gui.PrintlnOk("app[%s] killed", d.name)
	removePidFileIfOwned(pidFile, rec.supervisor)
	return nil
}

func (d *Daemon) _showVersion() {
	if d.serv == nil {
		return
	}

	tb := gui.NewTable()
	tb.Add(0, "App Name")
	tb.Add(0, "Version")
	tb.Add(0, "Author")
	tb.Add(1, d.name)
	tb.Add(1, d.serv.Version())
	tb.Add(1, d.serv.Author())
	tb.Show()
}

func (d *Daemon) _runCommand(command string) error {
	switch command {
	case Ko_Command_Start:
		return d.runWithDaemon(command)
	case Ko_Command_Reload:
		return d._reload()
	case Ko_Command_Stop:
		return d._stop()
	case Ko_Command_Kill:
		return d._kill()
	case Ko_Command_Restart:
		return d._restart()
	case Ko_Command_Help:
		commandLine.Help()
		return nil
	default:
		return d.runWithDaemon(commandLine.AllArgName()...)
	}
}

func (d *Daemon) Run() error {
	if d.serv == nil {
		return fmt.Errorf("serv not init")
	}

	d.pid = os.Getpid()
	if err := d.serv.Flag(d); err != nil {
		return fmt.Errorf("run app flag error: %w", err)
	}

	commandLine.Parse(os.Args[1:])
	if !d.isBackground {
		if flag := commandLine.Get(ko_command_version_arg); flag != nil && flag.has {
			d._showVersion()
			return nil
		}
		if flag := commandLine.Get(ko_command_version_long_arg); flag != nil && flag.has {
			d._showVersion()
			return nil
		}
	}

	method := Ko_Command_Start
	if commandLine.hasHelp() {
		method = Ko_Command_Help
	} else if f, err := d.Arg(0, TYPE_STRING); err == nil {
		method = f.String()
	}

	err := d._runCommand(method)
	if errors.Is(err, Err_App_Process_Exit_Unexpected) {
		os.Exit(1)
	}

	if err != nil && d.isBackground {
		os.Exit(1)
	}

	return err
}
