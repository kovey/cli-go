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
	pid           int
	args          []string
	mu            sync.RWMutex
	childPid      int
	cmd           *exec.Cmd
	wait          sync.WaitGroup
	childWG       sync.WaitGroup
	sig           chan os.Signal
	isBackground  bool
	pidFile       string
	serv          ServInterface
	name          string
	showUsage     bool
	childRunErr   error
	ctx           context.Context
	cancel        context.CancelFunc
	healthMu      sync.RWMutex
	status        ServiceStatus
	healthFails   int
	controlMu     sync.RWMutex
	control       *controlClient
	controlSocket string
	cfg           Config
	legacy        bool
	cmdLine       *CommandLine
}

func NewDaemon(name string) *Daemon {
	return newDaemon(name, Config{}, true)
}

func NewDaemonWithOptions(name string, opts ...Option) *Daemon {
	cfg := DefaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return newDaemon(name, cfg, false)
}

func newDaemon(name string, cfg Config, legacy bool) *Daemon {
	if legacy {
		cfg.EnvFile = env.Default
	}

	d := &Daemon{
		name:   name,
		sig:    make(chan os.Signal, 1),
		cfg:    cfg,
		legacy: legacy,
	}
	d.ctx, d.cancel = context.WithCancel(context.Background())
	// Load the configured env file before resolving the app name fallback so
	// APP_NAME from .env is honored without any package init side effect.
	d.loadEnvFile()
	if len(d.name) == 0 {
		d.name = os.Getenv(env.APP_NAME)
		if len(d.name) == 0 {
			panic("app name is empty")
		}
	}
	if ok, err := strconv.ParseBool(os.Getenv(Ko_Cli_Daemon_Background)); err == nil {
		d.isBackground = ok
	}
	d.filterArgs()
	d.applyDebugFromEnv()
	d.initCommandLine(d.name)
	return d
}

func (d *Daemon) filterArgs() {
	for _, arg := range os.Args {
		if arg == ko_command_daemon_arg && d.isBackground {
			continue
		}

		d.args = append(d.args, arg)
	}
}

func (d *Daemon) applyDebugFromEnv() {
	if dbl, err := env.Get(env.DEBUG_LEVEL); err == nil && len(dbl) > 0 {
		d.SetDebugLevel(debug.DebugType(dbl))
	}
	if showFile, err := env.GetInt(env.DEBUG_SHOW_FILE); err == nil {
		debug.SetFileLine(debug.FileLine(showFile))
	}
}

func (d *Daemon) initCommandLine(name string) {
	cl := NewCommandLine()
	cl.SetOutput(d.outWriter())
	cl.help.AppName = name
	cl.help.Title = fmt.Sprintf("command line of %s", name)
	d.cmdLine = cl
	d.registerBuiltinFlags(name)
	d.registerVersionFlags()
	d.registerHelpFlags()
}

func (d *Daemon) registerBuiltinFlags(name string) {
	cl := d.getCmdLine()
	cl.FlagArg(Ko_Command_Start, fmt.Sprintf("start app[%s]", name), 0)
	cl.FlagArg(Ko_Command_Reload, fmt.Sprintf("reload app[%s]", name), 0)
	cl.FlagArg(Ko_Command_Stop, fmt.Sprintf("stop app[%s]", name), 0)
	cl.FlagArg(Ko_Command_Kill, fmt.Sprintf("kill app[%s] with -9", name), 0)
	cl.FlagArg(Ko_Command_Restart, fmt.Sprintf("restart app[%s]", name), 0)
	cl.FlagNonValueLong(Ko_Command_Daemon, fmt.Sprintf("start app[%s] with daemon mode", name), Ko_Command_Start)
	cl.FlagNonValueLong(Ko_Command_Daemon, fmt.Sprintf("restart app[%s] and runned with daemon mode", name), Ko_Command_Restart)
}

// loadEnvFile loads d.cfg.EnvFile once during construction. A missing file is
// ignored; a parse/apply failure only logs a warning and never blocks startup.
func (d *Daemon) loadEnvFile() {
	if d.cfg.EnvFile == "" {
		return
	}

	if _, err := os.Stat(d.cfg.EnvFile); err != nil {
		return
	}

	var err error
	if d.cfg.EnvFile == env.Default {
		err = env.LoadDefault(d.clock().Now())
	} else {
		err = env.Load(d.cfg.EnvFile)
	}
	if err != nil {
		d.logWarn("load env[%s] error: %s", d.cfg.EnvFile, err)
	}
}

func (d *Daemon) getCmdLine() *CommandLine {
	if d.cmdLine == nil {
		d.cmdLine = NewCommandLine()
		d.cmdLine.SetOutput(d.outWriter())
	}

	return d.cmdLine
}

func (d *Daemon) term() {
	if d.cancel != nil {
		d.cancel()
	}
}

func (d *Daemon) CleanCommandLine(isCleanHelp bool) {
	cl := d.getCmdLine()
	cl.CleanDefaults()
	if isCleanHelp {
		return
	}

	d.registerHelpFlags()
}

func (d *Daemon) CleanCommandLineWith(flags CleanFlag) {
	cl := d.getCmdLine()
	cl.CleanDefaults()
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
	cl := d.getCmdLine()
	if serv == nil || isDefaultServUsage(serv) {
		cl.SetUsage(cl.PrintDefaults)
	} else {
		cl.SetUsage(serv.Usage)
	}
	if serv != nil && d.legacy {
		Usage = serv.Usage
	}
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
