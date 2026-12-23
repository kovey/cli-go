package app

import (
	"fmt"
	"strings"

	"github.com/kovey/debug-go/debug"
)

func (d *Daemon) registerVersionFlags() {
	commandLine.FlagNonValue(ko_command_version_arg, fmt.Sprintf("show app[%s] version", commandLine.help.AppName))
	commandLine.FlagNonValueLong(ko_command_version_long_arg, fmt.Sprintf("show app[%s] version", commandLine.help.AppName))
}

func (d *Daemon) registerHelpFlags() {
	commandLine.FlagNonValue(ko_command_help_arg, fmt.Sprintf("show app[%s] usage details", commandLine.help.AppName))
	commandLine.FlagArg(Ko_Command_Help, fmt.Sprintf("show app[%s] command usage details", commandLine.help.AppName), 0)
	commandLine.help.Args.Add(Ko_Command_Help, fmt.Sprintf("show app[%s] usage details", commandLine.help.AppName), false, "")
}

func (d *Daemon) FlagArg(name string, comment string, parents ...string) {
	if len(name) < 2 {
		debug.Warn("flag[%s] is too short", name)
		return
	}

	commandLine.FlagArg(name, comment, 0, parents...)
}

func (d *Daemon) FlagNonValueLong(name string, comment string, parents ...string) {
	if len(name) < 2 {
		debug.Warn("flag[%s] is too short", name)
		return
	}

	commandLine.FlagNonValueLong(name, comment, parents...)
}

func (d *Daemon) FlagNonValue(name string, comment string, parents ...string) {
	commandLine.FlagNonValue(name, comment, parents...)
}

func (d *Daemon) FlagLong(name string, def any, t Type, comment string, parents ...string) {
	if len(name) < 2 {
		debug.Warn("flag[%s] is too short", name)
		return
	}

	commandLine.FlagLong(name, def, t, comment, parents...)
}

func (d *Daemon) Flag(name string, def any, t Type, comment string, parents ...string) {
	commandLine.Flag(name, def, t, comment, parents...)
}

func (d *Daemon) Get(names ...string) (*Flag, error) {
	f := commandLine.Get(names...)
	if f == nil {
		return nil, fmt.Errorf("[%s] is not exists", strings.Join(names, "->"))
	}

	return f, nil
}

func (d *Daemon) Arg(index int, t Type) (*Flag, error) {
	f := commandLine.Arg(index)
	if f == nil {
		return nil, fmt.Errorf("[%d] is not exists", index)
	}

	f.t = t
	return f, nil
}
