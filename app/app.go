package app

import (
	"context"
	"time"

	"github.com/kovey/cli-go/v2/env"
	"github.com/kovey/debug-go/debug"
)

type CleanFlag byte

const (
	CleanDefault CleanFlag = 0
	CleanHelp    CleanFlag = 1
	CleanVersion CleanFlag = 1 << 1
)

// FlagRegistrar registers command line flags on an app.
type FlagRegistrar interface {
	Flag(name string, def any, t Type, comment string, parents ...string)
	FlagLong(name string, def any, t Type, comment string, parents ...string)
	FlagNonValueLong(name string, comment string, parents ...string)
	FlagNonValue(name string, comment string, parents ...string)
	FlagArg(name string, comment string, parents ...string)
}

// FlagReader reads parsed flags and positional arguments.
type FlagReader interface {
	Get(names ...string) (*Flag, error)
	Arg(index int, t Type) (*Flag, error)
}

// ContextProvider exposes the app lifecycle context.
type ContextProvider interface {
	Context() context.Context
}

// ChildRunner tracks child goroutines tied to the app context.
type ChildRunner interface {
	RunChild(func(AppInterface))
}

// CommandLineCleaner resets and renders command line usage state.
type CommandLineCleaner interface {
	UsageWhenErr()
	CleanCommandLineWith(flags CleanFlag)
}

// AppInterface is the full capability set composed from small interfaces.
type AppInterface interface {
	FlagRegistrar
	FlagReader
	ContextProvider
	ChildRunner
	CommandLineCleaner
	Name() string
	SetDebugLevel(t debug.DebugType)
}

type App struct {
	*Daemon
}

func loadEnv(now time.Time) {
	if !env.HasEnv() {
		return
	}

	if err := env.LoadDefault(now); err != nil {
		defaultLogger.Error(err.Error())
	}
}

// New creates an App configured with DefaultConfig plus opts.
func New(name string, opts ...Option) *App {
	return &App{Daemon: NewDaemon(name, opts...)}
}
