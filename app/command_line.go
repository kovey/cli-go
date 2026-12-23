package app

import (
	"fmt"
	"regexp"

	"github.com/kovey/debug-go/debug"
)

var Usage = func() {
	PrintDefaults()
}

var commandLine = NewCommandLine()

var (
	shortNamePattern = regexp.MustCompile("^[a-zA-Z]+$")
	longNamePattern  = regexp.MustCompile("^[a-zA-Z][a-zA-Z-]*[a-zA-Z]$")
)

func PrintDefaults() {
	commandLine.PrintDefaults()
}

func GetHelp() *Help {
	return commandLine.help
}

type flagOptions struct {
	name     string
	comment  string
	def      any
	t        Type
	index    int
	hasValue bool
	isShort  bool
	isArg    bool
}

type CommandLine struct {
	flags    *Flags
	others   []*Flag
	args     []string
	isParsed bool
	hasFlag  bool
	help     *Help
}

func NewCommandLine() *CommandLine {
	return &CommandLine{flags: NewFlags(), help: NewHelp("")}
}

func (c *CommandLine) CleanDefaults() {
	c.flags.Clean()
	c.help.Clean()
	c.others = nil
	c.args = nil
	c.isParsed = false
	c.hasFlag = false
}

func (c *CommandLine) PrintDefaults() {
	c.help.Show()
}

func (c *CommandLine) addFlag(opt flagOptions, parents ...string) {
	flag := &Flag{
		name:     opt.name,
		def:      opt.def,
		comment:  opt.comment,
		t:        opt.t,
		index:    opt.index,
		hasValue: opt.hasValue,
		isShort:  opt.isShort,
		isArg:    opt.isArg,
	}

	if len(parents) > 0 {
		c.addChildFlag(flag, parents)
		return
	}

	if c.flags.Has(flag.name) {
		debug.Warn("flag[%s] is registed", flag.name)
		return
	}

	c.flags.Add(flag)
	if flag.isArg {
		c.help.Commands.AddCommand(flag.name, flag.comment)
	} else {
		c.help.Args.Add(flag.name, flag.comment, flag.isShort, flag.def)
	}
}

func (c *CommandLine) addChildFlag(flag *Flag, parents []string) {
	parent := c.flags.Get(parents...)
	if parent == nil {
		debug.Warn("parent not found for flag[%s], parent chain: %v", flag.name, parents)
		return
	}

	if parent.children != nil && parent.children.Has(flag.name) {
		debug.Warn("flag[%s] is registed", flag.name)
		return
	}

	parent.AddChild(flag)
	pCmd := c.help.Get(parents...)
	if pCmd == nil {
		debug.Warn("help command not found for flag[%s], parent chain: %v", flag.name, parents)
		return
	}

	if flag.isArg {
		pCmd.AddCommand(flag.name, flag.comment)
	} else {
		pCmd.AddArg(flag.name, flag.comment, flag.isShort, flag.def)
	}
}

func (c *CommandLine) FlagArg(name, comment string, index int, parents ...string) {
	if err := c.checkLong(name); err != nil {
		debug.Erro(err.Error())
		return
	}

	c.addFlag(flagOptions{name: name, comment: comment, def: "", t: TYPE_STRING, index: index, isArg: true}, parents...)
}

func (c *CommandLine) FlagLong(name string, def any, t Type, comment string, parents ...string) {
	if err := c.checkLong(name); err != nil {
		debug.Erro(err.Error())
		return
	}

	c.addFlag(flagOptions{name: name, comment: comment, def: def, t: t, hasValue: true}, parents...)
}

func (c *CommandLine) Flag(name string, def any, t Type, comment string, parents ...string) {
	if err := c.checkShort(name); err != nil {
		debug.Erro(err.Error())
		return
	}

	c.addFlag(flagOptions{name: name, comment: comment, def: def, t: t, hasValue: true, isShort: true}, parents...)
}

func (c *CommandLine) FlagNonValueLong(name string, comment string, parents ...string) {
	if err := c.checkLong(name); err != nil {
		debug.Erro(err.Error())
		return
	}

	c.addFlag(flagOptions{name: name, comment: comment, def: "", t: TYPE_STRING}, parents...)
}

func (c *CommandLine) FlagNonValue(name string, comment string, parents ...string) {
	if err := c.checkShort(name); err != nil {
		debug.Erro(err.Error())
		return
	}

	c.addFlag(flagOptions{name: name, comment: comment, def: "", t: TYPE_STRING, isShort: true}, parents...)
}

func (c *CommandLine) Arg(index int) *Flag {
	if index < 0 || index >= len(c.others) {
		return nil
	}

	return c.others[index]
}

func (c *CommandLine) Get(names ...string) *Flag {
	return c.flags.Get(names...)
}

func (c *CommandLine) Args() []*Flag {
	return c.others
}

func (c *CommandLine) checkShort(name string) error {
	if shortNamePattern.MatchString(name) {
		return nil
	}

	return fmt.Errorf("expected short name[%s] is [a-zA-Z]", name)
}

func (c *CommandLine) checkLong(name string) error {
	if longNamePattern.MatchString(name) {
		return nil
	}

	return fmt.Errorf("expected long name[%s] is [a-zA-Z-]", name)
}
