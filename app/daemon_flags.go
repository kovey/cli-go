package app

import (
	"fmt"
	"strings"
)

func (d *Daemon) registerVersionFlags() {
	cl := d.getCmdLine()
	cl.FlagNonValue(ko_command_version_arg, fmt.Sprintf("show app[%s] version", cl.help.AppName))
	cl.FlagNonValueLong(ko_command_version_long_arg, fmt.Sprintf("show app[%s] version", cl.help.AppName))
}

func (d *Daemon) registerHelpFlags() {
	cl := d.getCmdLine()
	cl.FlagNonValue(ko_command_help_arg, fmt.Sprintf("show app[%s] usage details", cl.help.AppName))
	cl.FlagArg(Ko_Command_Help, fmt.Sprintf("show app[%s] command usage details", cl.help.AppName), 0)
	cl.help.Args.Add(Ko_Command_Help, fmt.Sprintf("show app[%s] usage details", cl.help.AppName), false, "")
}

func (d *Daemon) FlagArg(name string, comment string, parents ...string) {
	if len(name) < 2 {
		d.logWarn("flag[%s] is too short", name)
		return
	}

	d.getCmdLine().FlagArg(name, comment, 0, parents...)
}

func (d *Daemon) FlagNonValueLong(name string, comment string, parents ...string) {
	if len(name) < 2 {
		d.logWarn("flag[%s] is too short", name)
		return
	}

	d.getCmdLine().FlagNonValueLong(name, comment, parents...)
}

func (d *Daemon) FlagNonValue(name string, comment string, parents ...string) {
	d.getCmdLine().FlagNonValue(name, comment, parents...)
}

func (d *Daemon) FlagLong(name string, def any, t Type, comment string, parents ...string) {
	if len(name) < 2 {
		d.logWarn("flag[%s] is too short", name)
		return
	}

	d.getCmdLine().FlagLong(name, def, t, comment, parents...)
}

func (d *Daemon) Flag(name string, def any, t Type, comment string, parents ...string) {
	d.getCmdLine().Flag(name, def, t, comment, parents...)
}

func (d *Daemon) Get(names ...string) (*Flag, error) {
	f := d.getCmdLine().Get(names...)
	if f == nil {
		return nil, fmt.Errorf("[%s] is not exists", strings.Join(names, "->"))
	}

	return f, nil
}

func (d *Daemon) Arg(index int, t Type) (*Flag, error) {
	f := d.getCmdLine().Arg(index)
	if f == nil {
		return nil, fmt.Errorf("[%d] is not exists", index)
	}

	f.t = t
	return f, nil
}
