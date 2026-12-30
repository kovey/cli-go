package app

import (
	"io"
	"strings"
	"testing"
)

func newFuzzCommandLine() *CommandLine {
	cl := NewCommandLine()
	cl.SetOutput(io.Discard)
	cl.SetUsage(func() {})
	cl.FlagLong("name", "def", TYPE_STRING, "name")
	cl.Flag("n", "", TYPE_STRING, "short name")
	cl.FlagNonValueLong("verbose", "verbose output")
	cl.FlagArg("create", "create resource", 0)
	cl.FlagLong("path", "/tmp", TYPE_STRING, "path", "create")
	return cl
}

func FuzzCommandLineParse(f *testing.F) {
	seeds := []string{
		"--name=alice",
		"--name=alice --verbose",
		"--name",
		"-n value",
		"--help",
		"create --path=/tmp/x",
		"help",
		"--unknown",
		"",
		"-",
		"--",
		"-abc",
		"--=x",
		"--name=\"quoted value\"",
		"start --daemon",
		"--name=a=b=c",
		"\x00\xff weird",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		cl := newFuzzCommandLine()
		_ = cl.ParseE([]string{input})

		clFields := newFuzzCommandLine()
		_ = clFields.ParseE(strings.Fields(input))
	})
}
