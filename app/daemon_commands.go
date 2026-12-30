package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/kovey/cli-go/gui"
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
	d.logError(err.Error())
	d.printlnFailure("app[%s] %s", d.name, command)
	return err
}

func (d *Daemon) _reload() error {
	rec, ok := d.runningPidRecord()
	if !ok {
		return d.notRunning("reloaded")
	}

	pid := 0
	if rec.liveSupervisor() {
		pid = rec.supervisor
	} else if rec.liveWorker() {
		pid = rec.worker
	}
	if pid <= 0 {
		return d.notRunning("reloaded")
	}

	if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
		d.logError("app[%s] reloaded failure: %s", d.name, err)
		d.printlnFailure("app[%s] reloaded", d.name)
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
	if rec.liveSupervisor() {
		if err := syscall.Kill(rec.supervisor, syscall.SIGTERM); err != nil {
			d.logError("app[%s] stopped failure: %s", d.name, err)
			d.printlnFailure("pid[%d] of app[%s] stopped", rec.supervisor, d.name)
			return err
		}
	} else if rec.liveWorker() {
		pid = rec.worker
		if err := signalProcess(rec.worker, syscall.SIGTERM, true); err != nil {
			d.logError("app[%s] stopped failure: %s", d.name, err)
			d.printlnFailure("pid[%d] of app[%s] stopped", pid, d.name)
			return err
		}
	} else {
		return d.notRunning("stopped")
	}

	d.waitStopped(rec, pid, pidFile)
	d.printlnOk("pid[%d] of app[%s] stopped", pid, d.name)
	return nil
}

func (d *Daemon) waitStopped(rec pidRecord, pid int, pidFile string) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(d.stopTimeout())
	defer timeout.Stop()

	fmt.Fprint(d.outWriter(), "stopping.")
	count := 0
	for {
		select {
		case <-ticker.C:
			count++
			if count%10 == 0 {
				fmt.Fprint(d.outWriter(), ".")
			}
			if len(rec.livePids()) == 0 {
				fmt.Fprintln(d.outWriter(), ".")
				removePidFileIfOwned(pidFile, rec.supervisor)
				return
			}
		case <-timeout.C:
			fmt.Fprintln(d.outWriter(), ".")
			d.forceKillStopped(rec, pid, pidFile)
			return
		}
	}
}

func (d *Daemon) forceKillStopped(rec pidRecord, pid int, pidFile string) {
	d.logWarn("app[%s] pid[%d] not responding to SIGTERM, sending SIGKILL", d.name, pid)
	for _, livePid := range rec.livePids() {
		if err := signalProcess(livePid, syscall.SIGKILL, true); err != nil {
			d.logError("app[%s] pid[%d] SIGKILL failure: %s", d.name, livePid, err)
		}
	}

	if waitPidsGone(rec, time.Second) {
		removePidFileIfOwned(pidFile, rec.supervisor)
		return
	}

	d.logWarn("app[%s] pids still alive after SIGKILL", d.name)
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
		d.logError(err.Error())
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
			d.logError("pid[%d] of app[%s] killed failure", pid, d.name)
			errs = append(errs, fmt.Sprintf("pid[%d]: %s", pid, err.Error()))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("kill errors: %s", strings.Join(errs, "; "))
	}

	d.printlnOk("app[%s] killed", d.name)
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
	tb.ShowTo(d.outWriter())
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
		d.getCmdLine().Help()
		return nil
	default:
		return d.runWithDaemon(d.getCmdLine().AllArgName()...)
	}
}

func (d *Daemon) Run() error {
	return d.RunContext(context.Background(), os.Args[1:])
}

func (d *Daemon) RunContext(ctx context.Context, args []string) error {
	if ctx == nil {
		ctx = context.Background()
	}

	d.ctx, d.cancel = context.WithCancel(ctx)
	if d.serv == nil {
		return fmt.Errorf("serv not init")
	}

	d.pid = os.Getpid()
	if err := d.serv.Flag(d); err != nil {
		return fmt.Errorf("run app flag error: %w", err)
	}

	cl := d.getCmdLine()
	if err := cl.ParseE(args); err != nil {
		if errors.Is(err, ErrHelpRequested) {
			return nil
		}
		return err
	}

	if !d.isBackground && d.versionRequested(cl) {
		d._showVersion()
		return nil
	}

	return d._runCommand(d.resolveCommand(cl))
}

func (d *Daemon) versionRequested(cl *CommandLine) bool {
	for _, name := range []string{ko_command_version_arg, ko_command_version_long_arg} {
		if f := cl.Get(name); f != nil && f.has {
			return true
		}
	}

	return false
}

func (d *Daemon) resolveCommand(cl *CommandLine) string {
	if cl.hasHelp() {
		return Ko_Command_Help
	}

	if f, err := d.Arg(0, TYPE_STRING); err == nil {
		return f.String()
	}

	return Ko_Command_Start
}
