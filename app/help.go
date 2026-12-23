package app

import (
	"fmt"
	"strings"
)

type Help struct {
	Title    string
	AppName  string
	Commands *Commands
	Args     *Args
}

func NewHelp(appName string) *Help {
	return &Help{AppName: appName, Commands: NewCommands(), Args: NewArgs()}
}

func (h *Help) Clean() {
	h.Commands.Clean()
	h.Args.Clean()
}

func (h *Help) Show() {
	var builder strings.Builder
	hasCommands := len(h.Commands.commands) > 0
	builder.WriteString(h.Title)
	builder.WriteString(".\r\n\r\nUsage:\r\n    ")
	builder.WriteString(h.AppName)
	if h.Args.HasRequired() {
		builder.WriteString(" ")
		builder.WriteString(h.Args.HelpTitle())
	}
	if h.Args.HasOptions() {
		builder.WriteString(" [options]")
	}
	if hasCommands {
		builder.WriteString(" <command> [arguments]")
	}
	builder.WriteString("\r\n\r\n")
	if h.Args.HasRequired() {
		builder.WriteString(h.Args.FormatSub("    ", true))
		builder.WriteString("\r\n\r\n")
	}
	if h.Args.HasOptions() {
		builder.WriteString("The options are:\r\n")
		builder.WriteString(h.Args.FormatSub("    ", false))
		builder.WriteString("\r\n\r\n")
	}
	if hasCommands {
		builder.WriteString("The commands are:\r\n")
		builder.WriteString(h.Commands.Format(h.Commands.MaxLen()))
		builder.WriteString("\r\n\r\n")
		builder.WriteString(fmt.Sprintf(`Use "%s help <command>" for more information about a command.`, h.AppName))
	}
	fmt.Println(builder.String())
}

func (h *Help) Help(commands ...string) {
	var last *Command
	var prefix []string
	commMap := h.Commands
	for _, command := range commands {
		sub, ok := commMap.commands[command]
		if !ok {
			break
		}

		last = sub
		prefix = append(prefix, command)
		commMap = sub.commands
	}

	if last == nil {
		return
	}

	cs := prefix[:len(prefix)-1]
	if len(cs) > 0 {
		last.Help(fmt.Sprintf("%s %s", h.AppName, strings.Join(cs, " ")), h.AppName)
		return
	}

	last.Help(h.AppName, h.AppName)
}

func (h *Help) Get(commands ...string) *Command {
	var last *Command
	commMap := h.Commands
	for _, command := range commands {
		sub, ok := commMap.commands[command]
		if !ok {
			return nil
		}

		last = sub
		commMap = sub.commands
	}

	return last
}
