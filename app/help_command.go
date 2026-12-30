package app

import (
	"fmt"
	"io"
	"os"
	"strings"
)

type Commands struct {
	commandNames []string
	commands     map[string]*Command
}

func NewCommands() *Commands {
	return &Commands{commands: make(map[string]*Command)}
}

func (c *Commands) Clean() {
	c.commandNames = nil
	c.commands = make(map[string]*Command)
}

func (c *Commands) MaxLen() int {
	maxLen := 0
	for _, command := range c.commands {
		if len(command.Name) > maxLen {
			maxLen = len(command.Name)
		}
	}

	return maxLen
}

func (c *Commands) AddCommand(name, comment string) *Command {
	command, ok := c.commands[name]
	if !ok {
		command = &Command{commands: NewCommands(), args: NewArgs()}
		c.commands[name] = command
		c.commandNames = append(c.commandNames, name)
	}

	command.Name = name
	command.Comment = comment
	return command
}

func (c *Commands) AddArg(command, name, comment string, isShort, isRequired bool) {
	com, ok := c.commands[command]
	if !ok {
		return
	}

	var def any = ""
	if isRequired {
		def = nil
	}

	com.AddArg(name, comment, isShort, def)
}

func (c *Commands) AddSubCommand(parent, name, comment string) *Command {
	if com, ok := c.commands[parent]; ok {
		return com.AddCommand(name, comment)
	}

	return nil
}

func (c *Commands) Format(maxLen int) string {
	var res []string
	for _, name := range c.commandNames {
		res = append(res, c.commands[name].Format("    ", getSpace(maxLen, len(name))))
	}

	return strings.Join(res, "\r\n")
}

type Command struct {
	Name     string
	Comment  string
	commands *Commands
	args     *Args
}

func (c *Command) HelpSub(appName, command string) {
	c.helpSubTo(os.Stdout, appName, command)
}

func (c *Command) helpSubTo(w io.Writer, appName, command string) {
	if sub, ok := c.commands.commands[command]; ok {
		sub.helpTo(w, fmt.Sprintf("%s %s", appName, c.Name), appName)
	}
}

func (c *Command) Help(commandPrefix, appName string) {
	c.helpTo(os.Stdout, commandPrefix, appName)
}

func (c *Command) helpTo(w io.Writer, commandPrefix, appName string) {
	if w == nil {
		w = os.Stdout
	}

	var builder strings.Builder
	builder.WriteString(`"`)
	tmp := strings.Trim(strings.ReplaceAll(commandPrefix, appName, ""), " ")
	if len(tmp) > 0 {
		builder.WriteString(tmp)
		builder.WriteString(" ")
	}
	builder.WriteString(c.Name)
	builder.WriteString(`"`)
	builder.WriteString(fmt.Sprintf(` command of %s help details information.`, appName))
	builder.WriteString("\r\n\r\nUsage:\r\n    ")
	builder.WriteString(fmt.Sprintf("%s %s", commandPrefix, c.Name))
	if c.args.HasRequired() {
		builder.WriteString(" ")
		builder.WriteString(c.args.HelpTitle())
	}

	if c.args.HasOptions() {
		builder.WriteString(" [options]")
	}

	cms := c.commands.Format(c.commands.MaxLen())
	if len(cms) > 0 {
		builder.WriteString(" <command> [arguments]")
	}

	builder.WriteString("\r\n\r\n")
	if c.args.HasRequired() {
		builder.WriteString(c.args.FormatSub("        ", true))
		builder.WriteString("\r\n\r\n")
	}
	if c.args.HasOptions() {
		builder.WriteString("The options are:\r\n")
		builder.WriteString(c.args.FormatSub("    ", false))
		builder.WriteString("\r\n\r\n")
	}

	if len(cms) > 0 {
		builder.WriteString("The commands are:\r\n")
		builder.WriteString(cms)
		builder.WriteString("\r\n\r\n")
		builder.WriteString(fmt.Sprintf(`Use "%s %s help <command>" for more information about a command.`, commandPrefix, c.Name))
	}

	fmt.Fprintln(w, builder.String())
}

func (c *Command) AddArg(name, comment string, isShort bool, def any) {
	c.args.Add(name, comment, isShort, def)
}

func (c *Command) AddCommand(name, comment string) *Command {
	return c.commands.AddCommand(name, comment)
}

func (c *Command) Format(firstSpace, middleSpace string) string {
	return fmt.Sprintf("%s%s%s%s", firstSpace, c.Name, middleSpace, c.Comment)
}

func (c *Command) FormatArg(firstSpace string) string {
	return c.args.Format(firstSpace)
}
