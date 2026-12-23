package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"

	"github.com/kovey/cli-go/env"
	"github.com/kovey/debug-go/debug"
)

type Daemon struct {
	pid          int
	args         []string
	mu           sync.RWMutex
	childPid     int
	cmd          *exec.Cmd
	wait         sync.WaitGroup
	sig          chan os.Signal
	isBackground bool
	pidFile      string
	serv         ServInterface
	name         string
	showUsage    bool
	childRunErr  error
	ctx          context.Context
	cancel       context.CancelFunc
	healthMu     sync.RWMutex
	status       ServiceStatus
	healthFails  int
}

func NewDaemon(name string) *Daemon {
	if len(name) == 0 {
		name = os.Getenv(env.APP_NAME)
		if len(name) == 0 {
			panic("app name is empty")
		}
	}

	d := &Daemon{
		name: name,
		sig:  make(chan os.Signal, 1),
	}
	d.ctx, d.cancel = context.WithCancel(context.Background())
	if ok, err := strconv.ParseBool(os.Getenv(Ko_Cli_Daemon_Background)); err == nil {
		d.isBackground = ok
	}
	for _, arg := range os.Args {
		if arg == ko_command_daemon_arg && d.isBackground {
			continue
		}

		d.args = append(d.args, arg)
	}

	if dbl, err := env.Get(env.DEBUG_LEVEL); err == nil && len(dbl) > 0 {
		d.SetDebugLevel(debug.DebugType(dbl))
	}
	if showFile, err := env.GetInt(env.DEBUG_SHOW_FILE); err == nil {
		debug.SetFileLine(debug.FileLine(showFile))
	}

	commandLine.help.AppName = name
	commandLine.help.Title = fmt.Sprintf("command line of %s", name)
	commandLine.FlagArg(Ko_Command_Start, fmt.Sprintf("start app[%s]", name), 0)
	commandLine.FlagArg(Ko_Command_Reload, fmt.Sprintf("reload app[%s]", name), 0)
	commandLine.FlagArg(Ko_Command_Stop, fmt.Sprintf("stop app[%s]", name), 0)
	commandLine.FlagArg(Ko_Command_Kill, fmt.Sprintf("kill app[%s] with -9", name), 0)
	commandLine.FlagArg(Ko_Command_Restart, fmt.Sprintf("restart app[%s]", name), 0)
	commandLine.FlagNonValueLong(Ko_Command_Daemon, fmt.Sprintf("start app[%s] with daemon mode", name), Ko_Command_Start)
	commandLine.FlagNonValueLong(Ko_Command_Daemon, fmt.Sprintf("restart app[%s] and runned with daemon mode", name), Ko_Command_Restart)
	d.registerVersionFlags()
	d.registerHelpFlags()
	return d
}

func (d *Daemon) term() {
	d.cancel()
}

func (d *Daemon) CleanCommandLine(isCleanHelp bool) {
	commandLine.CleanDefaults()
	if isCleanHelp {
		return
	}

	d.registerHelpFlags()
}

func (d *Daemon) CleanCommandLineWith(flags CleanFlag) {
	commandLine.CleanDefaults()
	if flags&Clean_Version == 0 {
		d.registerVersionFlags()
	}

	if flags&Clean_Help == 0 {
		d.registerHelpFlags()
	}
}

func (d *Daemon) UsageWhenErr() {
	d.showUsage = true
}

func (d *Daemon) SetServ(serv ServInterface) {
	d.serv = serv
	Usage = serv.Usage
}

func (d *Daemon) Name() string {
	return d.name
}

func (d *Daemon) SetDebugLevel(t debug.DebugType) {
	debug.SetLevel(t)
}

func (d *Daemon) Context() context.Context {
	return d.ctx
}

func (d *Daemon) Pid() int {
	return d.pid
}

func (d *Daemon) PidString() string {
	return fmt.Sprintf("%d-%d", d.pid, d.getChildPid())
}

func (d *Daemon) getChildRunErr() error {
	d.mu.RLock()
	defer d.mu.RUnlock()

	return d.childRunErr
}

func (d *Daemon) setChildRunErr(err error) {
	d.mu.Lock()
	d.childRunErr = err
	d.mu.Unlock()
}

func (d *Daemon) getChildPid() int {
	d.mu.RLock()
	defer d.mu.RUnlock()

	return d.childPid
}

func (d *Daemon) setChildPid(pid int) {
	d.mu.Lock()
	d.childPid = pid
	d.mu.Unlock()
}

func (d *Daemon) resolvePidFile() string {
	if d.pidFile != "" {
		return d.pidFile
	}

	if d.serv != nil {
		d.pidFile = d.serv.PidFile(d)
	}

	return d.pidFile
}

func (d *Daemon) getCmd() *exec.Cmd {
	d.mu.RLock()
	defer d.mu.RUnlock()

	return d.cmd
}

func (d *Daemon) setCmd(cmd *exec.Cmd) {
	d.mu.Lock()
	d.cmd = cmd
	d.mu.Unlock()
}
