package app

import (
	"fmt"
	"strings"
)

type Arg struct {
	Name       string
	Comment    string
	IsShort    bool
	IsRequired bool
	Default    string
}

func (a *Arg) HelpName() string {
	if a.IsShort {
		return fmt.Sprintf("-%s", a.Name)
	}

	return fmt.Sprintf("--%s", a.Name)
}

func (a *Arg) NameLen() int {
	if a.IsShort {
		return len(a.Name) + 1
	}

	return len(a.Name) + 2
}

func (a *Arg) Format(firstSpace, middleSpace string) string {
	var builder strings.Builder
	builder.WriteString(firstSpace)
	if a.IsShort {
		builder.WriteString("-")
	} else {
		builder.WriteString("--")
	}

	builder.WriteString(a.Name)
	if len(a.Comment) > 0 || len(a.Default) > 0 {
		builder.WriteString(middleSpace)
	}

	if len(a.Comment) > 0 {
		builder.WriteString(a.Comment)
	}

	if len(a.Comment) > 0 && len(a.Default) > 0 && !strings.HasSuffix(a.Comment, ",") {
		builder.WriteString(",")
	}

	if len(a.Default) > 0 {
		builder.WriteString("default: ")
		builder.WriteString(a.Default)
	}

	return builder.String()
}

type Args struct {
	argNames []string
	args     map[string]*Arg
}

func NewArgs() *Args {
	return &Args{args: make(map[string]*Arg)}
}

func (a *Args) Clean() {
	a.argNames = nil
	a.args = make(map[string]*Arg)
}

func (a *Args) subMaxLen(isRequired bool) int {
	maxLen := 0
	for _, arg := range a.args {
		if arg.IsRequired != isRequired {
			continue
		}

		if arg.IsShort {
			if len(arg.Name)+1 > maxLen {
				maxLen = len(arg.Name) + 1
			}

			continue
		}

		if len(arg.Name)+2 > maxLen {
			maxLen = len(arg.Name) + 2
		}
	}

	return maxLen
}

func (a *Args) MaxLen() int {
	maxLen := 0
	for _, arg := range a.args {
		if arg.IsShort {
			if len(arg.Name)+1 > maxLen {
				maxLen = len(arg.Name) + 1
			}

			continue
		}

		if len(arg.Name)+2 > maxLen {
			maxLen = len(arg.Name) + 2
		}
	}

	return maxLen
}

func (a *Args) HelpTitle() string {
	var res []string
	for _, name := range a.argNames {
		if a.args[name].IsRequired {
			res = append(res, fmt.Sprintf("[%s]", a.args[name].HelpName()))
		}
	}
	return strings.Join(res, " ")
}

func (a *Args) HasRequired() bool {
	for _, name := range a.argNames {
		if a.args[name].IsRequired {
			return true
		}
	}

	return false
}

func (a *Args) HasOptions() bool {
	for _, name := range a.argNames {
		if !a.args[name].IsRequired {
			return true
		}
	}

	return false
}

func (a *Args) Add(name, comment string, isShort bool, def any) {
	arg, ok := a.args[name]
	if !ok {
		arg = &Arg{}
		a.args[name] = arg
		a.argNames = append(a.argNames, name)
	}

	arg.Name = name
	arg.Comment = comment
	arg.IsShort = isShort
	arg.IsRequired = def == nil
	arg.Default = ""
	if def != nil {
		arg.Default = fmt.Sprintf("%v", def)
	}
}

func (a *Args) FormatSub(space string, isRequired bool) string {
	maxLen := a.subMaxLen(isRequired)
	var res []string
	for _, name := range a.argNames {
		if a.args[name].IsRequired != isRequired {
			continue
		}
		res = append(res, a.args[name].Format(space, getSpace(maxLen, a.args[name].NameLen())))
	}

	return strings.Join(res, "\r\n")
}

func (a *Args) Format(space string) string {
	maxLen := a.MaxLen()
	var res []string
	for _, name := range a.argNames {
		res = append(res, a.args[name].Format(space, getSpace(maxLen, a.args[name].NameLen())))
	}

	return strings.Join(res, "\r\n")
}

func getSpace(maxLen, curLen int) string {
	res := "  "
	for i := 0; i < maxLen-curLen; i++ {
		res += " "
	}

	return res
}
