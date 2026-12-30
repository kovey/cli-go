package app

import (
	"io"
	"os"

	"github.com/kovey/cli-go/v2/gui"
)

func (d *Daemon) outWriter() io.Writer {
	if d != nil && d.cfg.Output != nil {
		return d.cfg.Output
	}

	return os.Stdout
}

func (d *Daemon) errWriter() io.Writer {
	if d != nil && d.cfg.ErrorOutput != nil {
		return d.cfg.ErrorOutput
	}

	return os.Stderr
}

func (d *Daemon) printlnOk(format string, args ...any) {
	gui.PrintlnOkTo(d.outWriter(), format, args...)
}

func (d *Daemon) printlnFailure(format string, args ...any) {
	gui.PrintlnFailureTo(d.outWriter(), format, args...)
}
