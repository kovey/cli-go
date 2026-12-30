package app

import (
	"errors"
	"fmt"
	"strings"
)

// Parse parses args into the registered flags and commands. It returns
// ErrHelpRequested when help output was printed.
func (c *CommandLine) Parse(args []string) error {
	if c.isParsed {
		return nil
	}

	c.args = args
	c.isParsed = true
	for {
		end, err := c.parseOne()
		if err == nil {
			if end {
				return c.finishParse()
			}
			continue
		}

		return c.parseError(err)
	}
}

func (c *CommandLine) finishParse() error {
	if !c.hasHelp() {
		return nil
	}

	c.Help()
	return ErrHelpRequested
}

func (c *CommandLine) parseError(err error) error {
	if errors.Is(err, ErrHelpRequested) {
		return ErrHelpRequested
	}

	defaultLogger.Error(err.Error())
	c.printUsage()
	return fmt.Errorf("parse command line error: %w", err)
}

func (c *CommandLine) findFlag(name string) *Flag {
	flag := c.flags.Get(append(c.AllArgName(), name)...)
	if flag == nil {
		flag = c.flags.Get(name)
	}

	return flag
}

func (c *CommandLine) parseShort() (bool, error) {
	name := strings.TrimLeft(c.args[0], "-")
	if err := c.checkShort(name); err != nil {
		return false, err
	}

	if name == "h" || name == "help" {
		c.printUsage()
		return false, ErrHelpRequested
	}

	flag := c.findFlag(name)
	if flag == nil {
		return false, fmt.Errorf("arg[%s] not defined", name)
	}

	var value = ""
	if len(c.args) >= 2 && len(c.args[1]) > 0 && c.args[1][0] != '-' {
		if !flag.hasValue {
			return false, fmt.Errorf("arg[%s] has not value", c.args[0])
		}

		value = c.args[1]
		c.args = c.args[2:]
	} else {
		if flag.hasValue {
			return false, fmt.Errorf("arg[%s] has value", c.args[0])
		}

		c.args = c.args[1:]
	}

	flag.value = value
	flag.has = true
	c.hasFlag = true
	return len(c.args) == 0, nil
}

func (c *CommandLine) parseLong() (bool, error) {
	arg := strings.TrimLeft(c.args[0], "-")
	if arg == "h" || arg == "help" {
		c.printUsage()
		return false, ErrHelpRequested
	}

	if !strings.Contains(arg, "=") {
		return c.parseLongNoValue(arg)
	}

	info := strings.SplitN(arg, "=", 2)
	if err := c.checkLong(info[0]); err != nil {
		return false, err
	}

	flag := c.findFlag(info[0])
	if flag == nil {
		return false, fmt.Errorf("arg[%s] not defined", info[0])
	}
	if !flag.hasValue {
		return false, fmt.Errorf("arg[%s] has not value", c.args[0])
	}

	flag.has = true
	flag.value = info[1]
	c.args = c.args[1:]
	c.hasFlag = true
	return len(c.args) == 0, nil
}

func (c *CommandLine) parseLongNoValue(arg string) (bool, error) {
	if err := c.checkLong(arg); err != nil {
		return false, err
	}

	flag := c.findFlag(arg)
	if flag == nil {
		return false, fmt.Errorf("arg[%s] not defined", arg)
	}
	if flag.hasValue {
		return false, fmt.Errorf("arg[%s] has value", arg)
	}

	flag.has = true
	c.args = c.args[1:]
	c.hasFlag = true
	return len(c.args) == 0, nil
}

func (c *CommandLine) parseOne() (bool, error) {
	if len(c.args) == 0 {
		return true, nil
	}

	arg := c.args[0]
	if c.hasFlag && !isFlagArg(arg) {
		return false, fmt.Errorf("arg[%s] format error", arg)
	}

	if isShortFlagArg(arg) {
		return c.parseShort()
	}
	if isLongFlagArg(arg) {
		return c.parseLong()
	}

	return c.parsePositional(arg)
}

func isFlagArg(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' {
		return false
	}

	return !(len(arg) >= 3 && arg[2] == '-')
}

func isShortFlagArg(arg string) bool {
	return len(arg) >= 2 && arg[0] == '-' && arg[1] != '-'
}

func isLongFlagArg(arg string) bool {
	return len(arg) >= 2 && arg[0] == '-' && arg[1] == '-'
}

func (c *CommandLine) parsePositional(arg string) (bool, error) {
	flag := c.findFlag(arg)
	if flag == nil {
		return false, fmt.Errorf("arg[%s] not defined", arg)
	}

	if arg == CommandHelp {
		if arg == flag.name {
			flag.value = arg
			flag.has = true
			c.others = append(c.others, flag)
		} else {
			c.others = append(c.others, &Flag{name: arg, value: arg, def: arg, t: TypeString, isArg: true, has: true})
		}
	} else {
		flag.has = true
		flag.value = arg
		c.others = append(c.others, flag)
	}

	c.args = c.args[1:]
	return len(c.args) == 0, nil
}

func (c *CommandLine) AllArgName() []string {
	var res []string
	for _, f := range c.others {
		res = append(res, f.String())
	}
	return res
}

func (c *CommandLine) hasHelp() bool {
	for _, other := range c.others {
		if other.name == CommandHelp {
			return true
		}
	}

	return false
}

func (c *CommandLine) Help() {
	var argNames []string
	for _, name := range c.AllArgName() {
		if name == CommandHelp {
			continue
		}

		argNames = append(argNames, name)
	}
	if len(argNames) == 0 {
		c.help.Show()
		return
	}

	c.help.Help(argNames...)
}
