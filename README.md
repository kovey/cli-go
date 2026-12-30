# cli-go

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.23-00ADD8?style=flat&logo=go)](https://go.dev/)
[![Test](https://github.com/kovey/cli-go/actions/workflows/test.yml/badge.svg)](https://github.com/kovey/cli-go/actions/workflows/test.yml)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![Version](https://img.shields.io/badge/version-v2.0.0-blue.svg)](https://github.com/kovey/cli-go/releases)

An embedded framework for single-machine Go CLI applications on Unix-like systems (Linux/macOS; Windows is not supported): hierarchical subcommands and typed flags, help and version output, `.env` configuration, terminal rendering, and a built-in lightweight supervisor for daemon mode with a worker control channel, heartbeat watchdog, configurable restart policies, PID session identity, and a schema v2 state file.

---

## Features

- **Per-instance configuration** — `app.New(name, opts...)` with `DefaultConfig`, `Config`, `DaemonConfig` and functional options (`WithConfig`, `WithDaemonConfig`, `WithLogger`, `WithOutput`, `WithErrorOutput`, `WithEnvFile`, `WithoutEnv`, `WithClock`)
- **Multi-instance isolation** — every `App`/`Daemon` owns its `CommandLine`, help state, context and configuration; multiple apps can coexist in one process without global command-line pollution
- **Error-returning API** — `CommandLine.Parse` returns `error` (`ErrHelpRequested` for help), `Run`/`RunContext` return `error`; library code never calls `os.Exit`
- **Hierarchical subcommands** — positional commands nested arbitrarily deep, with flags scoped per level and root fallback
- **Short & long flags** — typed values (`string`, `int`, `float64`, `bool`) and presence-only flags
- **Typed safe getters** — `GetString`/`GetInt`/`GetBool`/`GetFloat` return errors instead of panicking
- **Primary v2 names** — `TypeString`/`TypeInt`/`TypeBool`/`TypeFloat`, `CommandStart`/`CommandStop`/…, `ErrAppInit`/`ErrAppCrashLoop`/…, `DaemonBackgroundEnv`, `CleanDefault`/`CleanHelp`/`CleanVersion`; the v1 compatibility layer is fully removed in v2.0.0
- **Small capability interfaces** — `AppInterface` is composed from `FlagRegistrar`, `FlagReader`, `ContextProvider`, `ChildRunner`, `CommandLineCleaner`
- **Built-in daemon lifecycle** — launcher → supervisor → worker, atomic PID records with supervisor/worker session ids, readiness handshake (`start --daemon` waits for pid liveness and `ready==true`), graceful stop with timeout and `SIGKILL` process-group fallback, stale/corrupt PID cleanup
- **Supervisor ↔ worker control channel** — local Unix socket (`ctl.sock`, mode `0600`) carrying `hello`/`heartbeat`/`status`/`exit` messages; failures only warn and never block the worker
- **Heartbeat watchdog** — worker heartbeats every 1s by default; the supervisor kills the worker process group after `HeartbeatTimeout` (default 5s) and follows the normal restart policy
- **Configurable restart policy** — exponential backoff with optional jitter, `RestartAlways`/`RestartOnFailure`/`RestartNever`, `RestartMaxCount` + `RestartWindow` window with crash-loop detection (`ErrAppCrashLoop`, status `crash-loop`)
- **Schema v2 daemon state** — atomic `<pidfile>.state.json` with status, ready/healthy flags, last heartbeat, last errors and timestamps; `LoadDaemonState`/`Daemon.State`, strictly accepting `schema_version == 2` (0/1/3 and missing versions are rejected)
- **Optional Health/Ready callbacks** — `HealthInterface`, `ReadyInterface`, thread-safe `ServiceStatus`; bare services without the interfaces are treated as ready/healthy
- **Worker parent-process watch** — a background worker notices when its supervisor/parent is gone and exits gracefully
- **Injectable Logger/Output/Clock** — core daemon lifecycle logs go through `Logger` (default debug-go adapter); CLI output goes through `Config.Output` and `Config.ErrorOutput` stores the error output target; `Clock` is injectable for deterministic `.env` load timestamps
- **Atomic `.env` parsing** — `env.Load` parses and validates the whole file before applying anything; supports `export`, single/double quotes, key validation, comments, duplicate keys (last wins), and concurrent access via `sync.Mutex`; non-quoted values keep interior spaces and `=` characters and only have surrounding whitespace trimmed; the `app` package has no `init` side effect (constructors load `Config.EnvFile` explicitly)
- **Terminal tables, writer-aware status lines & Wrap** — bordered tables with Chinese/full-width alignment, `Println*To` writer variants, `Table.ShowTo`, and `Wrap.Columns()`/`Wrap.Lines()`
- **Optional async logging** — enabled with `DEBUG_ASYNC_OPEN=On` and `LOG_DIR`
- **Engineering hardening** — fuzz seed tests for flag and env parsing, real-binary daemon E2E test, race/coverage-threshold/example-build checks in CI

---

## Requirements

- **Go 1.23+**
- Unix-like operating system (Linux or macOS); daemon mode relies on Unix signals, process groups, sessions and Unix sockets, so Windows is not supported.

## Installation

```bash
go get -u github.com/kovey/cli-go/v2
```

The v2 module path is `github.com/kovey/cli-go/v2` (following Go's semantic import versioning rule: a module at major version v2+ carries the `/v2` suffix). v1 remains available at the un-suffixed module path `github.com/kovey/cli-go`.

```go
import "github.com/kovey/cli-go/v2/app"
```

---

## Quick Start

The recommended v2 API constructs an instance with `app.New`, options, and `RunContext`; errors are returned to `main`, which decides the exit code:

```go
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/kovey/cli-go/v2/app"
)

type simpleLogger struct{}

func (simpleLogger) Info(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[info] "+format+"\n", args...)
}

func (simpleLogger) Warn(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[warn] "+format+"\n", args...)
}

func (simpleLogger) Error(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[error] "+format+"\n", args...)
}

type MyService struct {
	*app.ServBase
}

func (s *MyService) Flag(a app.AppInterface) error {
	a.FlagLong("name", "world", app.TypeString, "your name")
	return nil
}

func (s *MyService) Init(a app.AppInterface) error {
	return nil
}

func (s *MyService) Run(a app.AppInterface) error {
	name, err := app.GetString(a, "name")
	if err != nil {
		return err
	}

	fmt.Printf("Hello, %s!\n", name)
	return nil
}

func main() {
	cfg := app.DefaultConfig()
	cfg.Daemon.StartTimeout = 5 * time.Second

	cli := app.New("hello",
		app.WithConfig(cfg),
		app.WithLogger(simpleLogger{}),
	)
	cli.SetServ(&MyService{})

	if err := cli.RunContext(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", err)
		os.Exit(1)
	}
}
```

```bash
$ go run main.go --name=Kovey
Hello, Kovey!
```

All constructors use the same configuration model: `app.New(name, opts...)` returns an `*App` and `app.NewDaemon(name, opts...)` returns a `*Daemon`; both start from `DefaultConfig()` and apply `Option`s. The bundled examples use `app.New`:

```go
cli := app.New("hello")
cli.SetServ(&MyService{})
if err := cli.Run(); err != nil {
	// main decides the exit code
	os.Exit(1)
}
```

### Execution Order

Construction (`New`, `NewDaemon`):

1. Builds the per-instance configuration (`DefaultConfig()` plus options) and binds it to the instance.
2. Loads `Config.EnvFile` if it exists (default `.env`; skipped by `WithoutEnv`; parse failure only warns). This happens before the name fallback so `APP_NAME` from `.env` is honored.
3. Resolves the app name: the explicit `name`, else `APP_NAME`, else panics when both are empty.
4. Applies `DEBUG_LEVEL` / `DEBUG_SHOW_FILE` when present.
5. Initializes the instance `CommandLine` (built-in commands, `--daemon` flags, help and version flags) bound to the instance `Output` writer.

`RunContext(ctx, args)` (and `Run()`, which calls `RunContext(context.Background(), os.Args[1:])`) performs, in order:

1. Derives the app context from `ctx`, records the PID, and fails with an error when no service is attached.
2. Calls `ServInterface.Flag` so the service can register flags.
3. Parses `args` with `CommandLine.Parse`. Parse errors are returned; `ErrHelpRequested` is treated as success (help was printed) and `RunContext` returns `nil`.
4. Handles `-v`/`--version` in the foreground by printing name/version/author.
5. Dispatches the command: positional `start` (default), `reload`, `stop`, `kill`, `restart`, `help`, or a custom subcommand.
6. Runs the service lifecycle (`runService`): record start time, apply debug env, `AsyncLog`, `Init` (error aborts with `ErrAppInit`), `Ready` check + status sync, then `Run`.
7. On exit: recover panics, cancel the context, wait for `RunChild` goroutines (bounded by `ShutdownTimeout`), send the control-channel exit reason, close the control client, and finally close async logging.

CLI syntax notes:

- Positional subcommands must appear **before** flags: use `app create --path=/tmp`, not `app --path=/tmp create`.
- Long value flags use `--name=value` (the `=` form is required; `--name value` is rejected).
- Long presence flags use `--verbose`.
- Short value flags use `-n value` (a separate value token); short presence flags use `-v`.
- Help forms: `-h`, `--help`, `help`, `<command> help`; help is printed to the instance output and `Parse` returns `ErrHelpRequested`.

---

## Options & Config

`app.New(name, opts...)` starts from `DefaultConfig()` and applies `Option`s in order. `Config` fields:

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `Daemon` | `DaemonConfig` | defaults below | Daemon lifecycle tuning |
| `Logger` | `Logger` | `nil` (debug-go adapter) | Daemon lifecycle logger |
| `Output` | `io.Writer` | `os.Stdout` | CLI output: help/usage, version table, status/progress lines |
| `ErrorOutput` | `io.Writer` | `os.Stderr` | Error output target stored in the instance config |
| `EnvFile` | `string` | `".env"` | Env file loaded once during construction; empty disables loading |
| `Clock` | `Clock` | real clock (`time.Now`) | Injectable clock |

`DaemonConfig` fields and defaults:

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `StartTimeout` | `time.Duration` | `10s` | `start --daemon` readiness handshake timeout |
| `StartPollInterval` | `time.Duration` | `100ms` | Readiness polling interval |
| `StopTimeout` | `time.Duration` | `30s` | `stop` command wait before `SIGKILL` |
| `ShutdownTimeout` | `time.Duration` | `25s` | Supervisor worker stop wait and `RunChild` wait timeout |
| `RestartInitial` | `time.Duration` | `1s` | Initial restart backoff |
| `RestartMax` | `time.Duration` | `30s` | Maximum restart backoff / jitter clamp |
| `RestartJitter` | `float64` | `0` | Jitter ratio in `[0,1]`; `0` is deterministic |
| `HealthyUptime` | `time.Duration` | `60s` | Worker uptime after which backoff resets to `RestartInitial` |
| `RestartPolicy` | `RestartPolicy` | `RestartAlways` | `RestartAlways`, `RestartOnFailure`, or `RestartNever` |
| `RestartMaxCount` | `int` | `0` | Max restarts within `RestartWindow`; `0` means unlimited |
| `RestartWindow` | `time.Duration` | `0` | Sliding window for `RestartMaxCount`; `0` means no pruning |
| `HealthCheckInterval` | `time.Duration` | `5s` | Health/Ready tick interval |
| `HealthFailureThreshold` | `int` | `3` | Consecutive health failures that trigger `ErrAppUnhealthy` |
| `ParentPollInterval` | `time.Duration` | `1s` | Background worker parent-PID poll interval |
| `EnvReloadInterval` | `time.Duration` | `1s` | `.env` mtime check interval in event loops |
| `HeartbeatInterval` | `time.Duration` | `1s` | Worker heartbeat send / supervisor watchdog tick interval |
| `HeartbeatTimeout` | `time.Duration` | `5s` | Supervisor kills the worker when no heartbeat arrives for this long |

Functional options:

| Option | Effect |
|--------|--------|
| `WithConfig(c Config)` | Replaces the entire `Config` (start from `DefaultConfig()` to preserve outputs/clock/env defaults) |
| `WithDaemonConfig(d DaemonConfig)` | Replaces `Config.Daemon` |
| `WithLogger(l Logger)` | Sets the daemon lifecycle logger |
| `WithOutput(w io.Writer)` | Sets the CLI output writer |
| `WithErrorOutput(w io.Writer)` | Sets the error output writer |
| `WithEnvFile(path string)` | Loads `.env` from a custom path during construction |
| `WithoutEnv()` | Disables env-file loading (`EnvFile = ""`) |
| `WithClock(c Clock)` | Sets the clock used for default `.env` load timestamps |

`Clock` exposes a single method:

```go
type Clock interface {
	Now() time.Time
}
```

The injected clock is used when a default `.env` file is loaded through `env.LoadDefault(clock.Now())` so tests can control the reload timestamp deterministically. State-file timestamps continue to use UTC wall-clock time.

### Construction Options

- `app.New(name, opts...)` and `app.NewDaemon(name, opts...)` both start from `DefaultConfig()` plus the supplied options; there is no zero-value configuration fallback or package-level override.
- Per-instance tuning uses `WithConfig`, `WithDaemonConfig`, `WithLogger`, `WithOutput`, `WithErrorOutput`, `WithEnvFile`, `WithoutEnv`, or `WithClock`.
- New code should use `app.New(name, opts...)` + options + `RunContext`.

---

## API Reference

### Application (`App` / `Daemon`)

`app.New(name, opts...)` returns an `*App` wrapping a `*Daemon`; `app.NewDaemon(name, opts...)` returns a `*Daemon` directly. An empty name falls back to `APP_NAME` (including values loaded from the configured env file); if both are empty it panics. `App` embeds `*Daemon`, so methods such as `SetServ`, `Run`, `RunContext`, `Context`, `ServiceStatus`, `State`, `Pid` and `PidString` are promoted onto `*App`.

`AppInterface` is composed from small capability interfaces; it is passed to service callbacks:

```go
type FlagRegistrar interface {
	Flag(name string, def any, t Type, comment string, parents ...string)
	FlagLong(name string, def any, t Type, comment string, parents ...string)
	FlagNonValueLong(name string, comment string, parents ...string)
	FlagNonValue(name string, comment string, parents ...string)
	FlagArg(name string, comment string, parents ...string)
}

type FlagReader interface {
	Get(names ...string) (*Flag, error)
	Arg(index int, t Type) (*Flag, error)
}

type ContextProvider interface {
	Context() context.Context
}

type ChildRunner interface {
	RunChild(func(AppInterface))
}

type CommandLineCleaner interface {
	UsageWhenErr()
	CleanCommandLineWith(flags CleanFlag)
}

type AppInterface interface {
	FlagRegistrar
	FlagReader
	ContextProvider
	ChildRunner
	CommandLineCleaner
	Name() string
	SetDebugLevel(t debug.DebugType)
}
```

Common methods:

| Method | Description |
|--------|-------------|
| `Get(names ...string) (*Flag, error)` | Look up a registered flag by name path (e.g. `Get("name")`, `Get("create", "path")`, `Get("create", "build", "to-user")`). Returns an error if not registered. |
| `Arg(index int, t Type) (*Flag, error)` | Return the positional argument at `index`; returns an error when the index is out of range. |
| `Name() string` | Application name. |
| `Context() context.Context` | Context canceled on shutdown signals, when `Run` returns, on a health-check failure, when a background worker's parent disappears, or when the caller cancels the context passed to `RunContext`. Long-running services should wait on `Context().Done()` and return cleanly. |
| `SetDebugLevel(t debug.DebugType)` | Set the process-wide debug-go log level (debug-go itself is global). |
| `UsageWhenErr()` | If set, calls `serv.Usage()` when `Run` returns an error. |
| `CleanCommandLineWith(flags CleanFlag)` | Clear all registered/parsed flags on this instance's command line, then re-register built-in version flags unless `CleanVersion` is set and help flags unless `CleanHelp` is set (`CleanDefault` = 0, `CleanHelp` = 1, `CleanVersion` = 2). |
| `RunChild(call func(AppInterface))` | Run `call` asynchronously in a loop tracked by the shutdown wait group; a normal return ends it, while a panic is recovered and retried with exponential backoff (5s initial, 60s max) until it succeeds or `Context` is canceled. Used by `ServBase.AsyncLog`. |

Additional methods on `*App`/`*Daemon`:

| Method | Description |
|--------|-------------|
| `SetServ(serv ServInterface)` | Attach the service implementation; wires the instance usage function (`serv.Usage` when custom, otherwise default help printing). |
| `Run() error` | Calls `RunContext(context.Background(), os.Args[1:])`. |
| `RunContext(ctx context.Context, args []string) error` | Run the application with an explicit context and argument slice; returns errors instead of exiting. |
| `Pid() int` / `PidString() string` | Current process PID and its `<pid>-<childPid>` string form. |
| `ServiceStatus() ServiceStatus` | Thread-safe snapshot of the latest readiness/health results (zero value when no service is attached). |
| `State() (*DaemonState, error)` | Read the daemon state file associated with the resolved PID file. |

### Command Line (`CommandLine`)

Each app owns a `CommandLine`; it can also be constructed directly with `app.NewCommandLine()`, configured with `SetOutput(io.Writer)` and `SetUsage(func())`, and used independently:

```go
cl := app.NewCommandLine()
cl.FlagLong("name", "world", app.TypeString, "your name")

err := cl.Parse([]string{"--name=Kovey"})
if errors.Is(err, app.ErrHelpRequested) {
	err = nil // help was printed
}
```

| Method | Description |
|--------|-------------|
| `Parse(args []string) error` | Parse arguments; returns an error on invalid input and `ErrHelpRequested` when help was printed. |
| `NewCommandLine() *CommandLine` | Create a standalone command line. |
| `SetOutput(w io.Writer)` / `SetUsage(fn func())` | Bind output writer (also help writer) and custom usage callback. |
| `CleanDefaults()` | Clear registered flags, help state and parsed args. |
| `Flag` / `FlagLong` / `FlagNonValue` / `FlagNonValueLong` / `FlagArg` | Registration methods. |
| `Get(names ...string) *Flag` / `Arg(index int) *Flag` / `Args() []*Flag` | Lookup registered flags, positional argument at index, and the parsed positional list. |

Each instance owns its `CommandLine` and help state; there are no package-level command-line singletons or global parse/help helpers. Instance help is printed through `CommandLine.Help()`, and the default instance usage output is wired through `SetUsage`.

### Service (`ServInterface`)

Implement `app.ServInterface`; embed `app.ServBase` for default implementations of most methods.

| Method | Signature | When it is called / what it does |
|--------|-----------|----------------------------------|
| `Flag` | `Flag(AppInterface) error` | Before argument parsing — register flags and subcommands here. |
| `Init` | `Init(AppInterface) error` | After parsing/dispatch and before `Ready`/`Run`. An error aborts startup with `ErrAppInit`. |
| `Run` | `Run(AppInterface) error` | Main application logic; its error is returned by `RunContext`/`Run`. |
| `AsyncLog` | `AsyncLog(AppInterface)` | Before `Init`; the `ServBase` implementation starts async logging when enabled. |
| `AsyncLogClose` | `AsyncLogClose(AppInterface)` | Called during shutdown after the context is canceled and `RunChild` goroutines finished. |
| `Reload` | `Reload(AppInterface) error` | On `SIGUSR1` (hot reload). |
| `Panic` | `Panic(AppInterface)` | After a panic is recovered from `Run` (error becomes `ErrAppRun`). |
| `Usage` | `Usage()` | Usage/help output hook; called on a `Run` error when `UsageWhenErr()` was set. `ServBase.Usage` is a no-op default, and custom `Usage` overrides are wired through `SetServ`. |
| `PidFile` | `PidFile(AppInterface) string` | PID file path; the `ServBase` implementation uses `PID_FILE` or `<cwd>/<appname>.run.pid`. |
| `Version` | `Version() string` | Version shown by `-v`/`--version` (default `0.0.0`). |
| `Author` | `Author() string` | Author shown by `-v`/`--version` (default `kovey`). |

`ServBase` provides ready-to-use defaults for `Version`, `Author`, `PidFile`, `Flag`, `Reload`, `Panic`, `Usage`, `AsyncLog`, `AsyncLogClose`, plus no-op `Health`/`Ready` callbacks. `Init` and `Run` are **not** implemented by `ServBase` and must be provided by the service.

### Registering Flags

| Method | CLI form | Example |
|--------|----------|---------|
| `Flag(name, def, t, comment, parents...)` | short value: `-n value` | `a.Flag("n", 1, app.TypeInt, "count")` |
| `FlagLong(name, def, t, comment, parents...)` | long value: `--name=value` | `a.FlagLong("name", "default", app.TypeString, "name")` |
| `FlagNonValue(name, comment, parents...)` | short presence: `-v` | `a.FlagNonValue("v", "verbose")` |
| `FlagNonValueLong(name, comment, parents...)` | long presence: `--verbose` | `a.FlagNonValueLong("verbose", "verbose mode")` |
| `FlagArg(name, comment, parents...)` | positional subcommand/argument | `a.FlagArg("create", "create resource")` |

Short names must match `[a-zA-Z]+`; long names must match `[a-zA-Z][a-zA-Z-]*[a-zA-Z]`. Registering under a missing parent chain or a duplicate name logs a warning and is ignored. Default values are type-checked when registered (a mismatch panics).

#### Flags / Args hierarchy

The variadic `parents` arguments scope a flag or positional command under preceding positional commands, forming a flag tree (`Flags`) with positional subcommands/arguments (`Args`/`Commands`):

```go
// Root-level flags
a.FlagLong("name", "app", app.TypeString, "application name")

// Subcommand "create"
a.FlagArg("create", "create a resource")
a.FlagLong("path", "/tmp", app.TypeString, "output path", "create")

// Nested subcommand "create build"
a.FlagArg("build", "build the created resource", "create")
a.FlagLong("to-user", "admin", app.TypeString, "target user", "create", "build")
```

```bash
$ ./app create --path=/tmp
$ ./app create build --to-user=kovey
```

Flag lookup first tries the current positional path and then falls back to root. Positional commands themselves must appear before flags in the argument list (for example `app create --path=/tmp`).

#### Flag Types

```go
app.TypeString  // string flag type
app.TypeInt     // int flag type
app.TypeBool    // bool flag type (parsed with strconv.ParseBool)
app.TypeFloat   // float64 flag type
```

Built-in command name constants: `CommandStart`, `CommandReload`, `CommandStop`, `CommandKill`, `CommandRestart`, `CommandDaemon`, `CommandHelp`. The daemon background environment variable name is `DaemonBackgroundEnv` (`KO_CLI_DAEMON_BACKGROUND`).

#### Retrieving Values

```go
name, err := a.Get("name")                    // root-level flag
path, err := a.Get("create", "path")          // hierarchical flag
user, err := a.Get("create", "build", "to-user")
arg, err := a.Arg(0, app.TypeString)          // first positional argument
```

`Flag` accessors:

| Method | Description |
|--------|-------------|
| `String() string` | String value, or the default when not supplied; for positional arguments returns the registered positional token. |
| `Int() int` | Integer value. |
| `Bool() bool` | Boolean value. |
| `Float() float64` | Float value. |
| `IsInput() bool` | True when the flag/argument was present on the command line. |

Compatibility and panic behavior:

- `Get` returns an error when the flag is not registered; `Arg` returns an error when the index is out of range.
- Typed accessors (`String`, `Int`, `Bool`, `Float`) retain their historical panic behavior: they panic on a type mismatch, on a non-value flag, or when a value flag was not supplied and has a nil default; invalid input values also panic.
- Non-value flags (`FlagNonValue`, `FlagNonValueLong`) have no value; test them with `IsInput()`, not the typed accessors.

#### Typed Safe Getters

For code that must not panic, use `GetString`, `GetInt`, `GetBool`, or `GetFloat`. They accept any `FlagReader` (an `AppInterface`, `*App`, or `*Daemon`) and return errors for missing flags, type mismatches, non-value flags, a nil reader, missing defaults, or unparsable input:

```go
func (s *MyService) Run(a app.AppInterface) error {
	name, err := app.GetString(a, "name")
	if err != nil {
		return err
	}
	count, err := app.GetInt(a, "count")
	if err != nil {
		return err
	}
	verbose, err := app.GetBool(a, "verbose")
	if err != nil {
		return err
	}
	ratio, err := app.GetFloat(a, "ratio")
	if err != nil {
		return err
	}
	fmt.Println(name, count, verbose, ratio)
	return nil
}
```

Notes:

- `GetString` on a positional argument returns its registered name, matching `Flag.String`.
- `GetInt`/`GetBool`/`GetFloat` reject positional arguments with an error.
- A non-value flag returns a "does not accept a value" error.

#### Errors

| Name | Meaning |
|------|---------|
| `ErrAppInit` | Service `Init` failed |
| `ErrAppRun` | Service `Run` panicked |
| `ErrNotRestart` | Service requested no restart |
| `ErrAppProcessExitUnexpected` | Unexpected process exit |
| `ErrAppUnhealthy` | Consecutive health failures reached the threshold |
| `ErrAppParentExited` | Background worker's parent process changed |
| `ErrAppCrashLoop` | Restart count exceeded the configured window limit |
| `ErrHelpRequested` | `CommandLine.Parse` printed help and requested normal exit (`RunContext` treats it as success) |

---

## Daemon Mode

### Process Model

```
$ ./myapp start --daemon
  launcher (foreground CLI process)
      │  spawns supervisor with setsid, KO_CLI_DAEMON_BACKGROUND=true,
      │  waits for pid liveness + state ready==true, then exits
      ▼
  supervisor process (setsid; owns PID file + state file + control socket,
                      starts/restarts worker, watches heartbeat)
      │  spawns worker with setsid, KO_CLI_DAEMON_BACKGROUND=true,
      │  and KO_CLI_CONTROL_SOCKET=<path>; worker args omit --daemon
      ▼
  worker process (setsid; runs AsyncLog → Init → Ready → Run,
                  handles signals, parent watch, .env reload, heartbeats)
```

The launcher is the foreground process that reports startup success once the PID file records live supervisor and worker processes **and** the daemon state file reports `ready: true`. After that handshake the launcher exits; the worker's parent is the supervisor.

Daemon mode requires a built binary: launching `--daemon` through `go run` is rejected because the launcher re-executes the binary path.

### Control Channel

The supervisor owns a local Unix socket control channel used by its worker:

- The socket is created in an internal temporary directory (`cli-go-ctl-*`, mode `0700`) as `ctl.sock` with mode `0600`, and the directory is removed when the supervisor closes the channel.
- The supervisor injects `KO_CLI_CONTROL_SOCKET=<path>` into the worker environment when spawning it.
- Frames are newline-delimited JSON with fields `type`, `pid`, `ready`, `healthy`, `ready_error`, `health_error`, and `reason`.
- Message types: `hello` (worker handshake), `heartbeat` (worker periodic heartbeat), `status` (ready/health snapshot), and `exit` (worker exit reason).
- Worker side: if the socket env var is absent, dialing fails, or the server is gone, the worker logs a warning and keeps running without the control channel.
- Supervisor side: a control-server startup failure only logs a warning (non-blocking); malformed JSON frames are logged and discarded; messages whose `pid` does not match the current worker PID are ignored.
- Every accepted message refreshes the supervisor's last-heartbeat timestamp and updates `last_heartbeat_at` in the state file; `status` messages update `ready`/`healthy`/errors; `exit` messages record the exit reason used in `last_exit_error`.

### Built-in Commands

| Command | Behavior |
|---------|----------|
| `start` | Run the service in the foreground. |
| `start --daemon` | Start background daemon mode: launcher → supervisor → worker, waiting for the readiness handshake. |
| `reload` | Send `SIGUSR1` to the supervisor (forwarded to the worker) or the worker; triggers `ServInterface.Reload`. |
| `stop` | Send `SIGTERM` to the supervisor (or the worker process group if the supervisor is gone), wait for all recorded PIDs to exit (`StopTimeout`, default 30s), then `SIGKILL` process groups; removes the PID file if still owned. |
| `kill` | Send `SIGKILL` to every live recorded PID's process group and remove the PID file if still owned. |
| `restart --daemon` | Stop the running instance and start it again as a daemon (`restart` without `--daemon` stops it and runs in the foreground). |
| `-v`, `--version` | Print a table with app name, `Version()`, and `Author()` (foreground only). |
| `help`, `-h`, `--help`, `<command> help` | Show global or per-command help. |

### Reliability Guarantees and Invariants

- **PID identity** — the default PID file path is `<cwd>/<appname>.run.pid`, overridable via `PID_FILE` or `ServInterface.PidFile`. Files are written atomically with a same-directory temp file, `fsync`, mode `0644`, and `rename`. The format is strictly four segments: `supervisor-worker-supervisorSid-workerSid` (session ids come from `syscall.Getsid`; supervisor sid must be `> 0`, worker sid must be `> 0` when `worker > 0`). Files with 1/2/3 segments, non-positive session ids, or malformed content are invalid and treated as stale/corrupt.
- **PID liveness with PID reuse protection** — liveness requires the PID to be alive **and** its recorded session id to be positive and equal to `Getsid(pid)`. A pid whose session does not match (PID reuse) or whose recorded sid is non-positive never matches, so signals are never sent to an unrelated process.
- **Stale/corrupt PID cleanup** — `start` removes stale or corrupt PID files before launching; `reload`/`stop`/`kill` clean stale/corrupt/reused files and report the app as not running; the supervisor acquires the file exclusively and retries once after removing a stale/corrupt leftover. Removal is owner-checked where applicable.
- **Startup readiness handshake** — the launcher polls every `StartPollInterval` (default `100ms`, printing progress dots) until both supervisor and worker PIDs are alive (with matching sids) **and** the daemon state file has `ready: true`, bounded by `StartTimeout` (default `10s`). It fails fast if the child exits. On timeout it sends `SIGTERM` to the launcher child, waits `500ms`, then `SIGKILL`s live recorded PIDs and the child, and removes the PID file if owned.
- **Heartbeat watchdog** — the worker sends heartbeats every `HeartbeatInterval` (default `1s`). The supervisor checks every `HeartbeatInterval`; if the worker has been alive but silent for more than `HeartbeatTimeout` (default `5s`), it records the reason `worker heartbeat timeout after <timeout>`, logs an error, and `SIGKILL`s the worker process group. The exit then flows through normal backoff/restart policy handling, and the timeout reason is recorded in `last_exit_error`.
- **Supervised restarts** — when the worker exits (error, panic, normal return, or heartbeat kill), the supervisor applies the configured policy:
  - `RestartAlways` restarts on any exit.
  - `RestartOnFailure` restarts on a non-nil exit error or a non-clean exit reason; a clean exit stops the supervisor gracefully with no error.
  - `RestartNever` never restarts; the supervisor stops gracefully (returning the worker error when there was one).
  - Backoff starts at `RestartInitial` (default `1s`) and doubles up to `RestartMax` (default `30s`), resetting to `RestartInitial` after a worker stayed up for at least `HealthyUptime` (default `60s`). Jitter (`RestartJitter`, clamped to `[0,1]`) scales the delay by a random factor in `[1-jitter, 1+jitter]`; the result is clamped to `RestartMax`, and `0` jitter keeps the exact deterministic backoff.
  - With `RestartMaxCount > 0`, restart timestamps are counted inside the sliding `RestartWindow` (`0` means no pruning). Exceeding the limit enters crash-loop handling: status becomes `crash-loop`, the supervisor returns an error wrapping `ErrAppCrashLoop` (`<n> restarts in <window>: <last error>`), keeps the state file for diagnosis, and removes the PID file. Worker startup failures also schedule a restart; a PID file write failure stops the supervisor.
- **Graceful shutdown order** — `runService` registers `shutdownService` and then `recoverRunService`, so on exit the order is:
  1. Recover from a panic (`run.Panic`, set `ErrAppRun`, call `serv.Panic`), logging the total run time.
  2. Cancel the app context (`term()`).
  3. Wait for `RunChild` goroutines, bounded by `ShutdownTimeout` (default `25s`); a timeout logs a warning and does not block forever.
  4. Send the control-channel `exit` reason (when there is a child run error) and close the control client.
  5. Close async logging (`ServBase.AsyncLogClose`) — always after the child goroutines have stopped.
- **Graceful stop** — on `SIGINT`/`SIGTERM` the supervisor cancels its context, sends `SIGTERM` to the worker process group, waits up to `ShutdownTimeout`, then sends `SIGKILL` to the worker process group, closes the control server, removes the PID file if owned, and removes the state file only when not in crash-loop and still owned. The `stop` command waits up to `StopTimeout` for all live recorded PIDs to disappear before force-killing process groups and removing the PID file if owned.
- **Signals** — foreground processes and background workers handle `SIGINT`/`SIGTERM` (cancel the context for graceful shutdown), `SIGUSR1` (call `Reload`), and `SIGUSR2` (accepted, no worker-side action). The supervisor handles `SIGINT`/`SIGTERM` for graceful shutdown and forwards `SIGUSR1`/`SIGUSR2` to the worker; if no worker is running, `SIGUSR1` triggers `Reload` directly.
- **Parent process watch** — a background worker polls `os.Getppid()` every `ParentPollInterval` (default `1s`). When the parent PID changes (the supervisor disappeared), the worker logs a warning, records `ErrAppParentExited`, and cancels its context so it can exit gracefully. Foreground applications do not enable this watcher.
- **`.env` reload** — the supervisor and the foreground/worker event loops call `loadEnv` every `EnvReloadInterval` (default `1s`), checking `env.HasEnv()` for `.env` changes and reloading via `env.LoadDefault`.
- **No `os.Exit` in library code** — `Run`, `RunContext`, and `CommandLine.Parse` return errors (or `nil` after help). Background worker/supervisor errors are returned to the caller, and `main` decides the exit code (the bundled examples do `os.Exit(1)` on error).
- **Graceful exit requirement** — services that run long-lived loops must observe `Context().Done()` and return; otherwise signals, health failures, and parent-exit events cannot complete a graceful stop.

### Health & Readiness (optional)

`ServInterface` is unchanged. Two optional interfaces can be implemented on top of it:

```go
type HealthInterface interface {
	Health(a app.AppInterface) error
}

type ReadyInterface interface {
	Ready(a app.AppInterface) error
}
```

```go
type MyService struct {
	*app.ServBase
}

func (s *MyService) Ready(a app.AppInterface) error {
	// Return a non-nil error while dependencies are still warming up.
	return nil
}

func (s *MyService) Health(a app.AppInterface) error {
	// Return a non-nil error when a dependency check fails.
	return nil
}
```

- `ServBase` provides no-op `Health` and `Ready` methods, so services embedding it are ready and healthy by default.
- A non-nil service that does not implement `ReadyInterface`/`HealthInterface` (a bare service) is treated as ready/healthy (`Ready=true`/`Healthy=true`) when callbacks are checked, so existing services need no changes. When no service is attached at all (`d.serv == nil`), the status stays zero-value.
- `Ready` is called once right after `Init` succeeds, then on every health tick before `Health`. A failure sets `Ready=false` and records `LastReadyError`; it is retried on later ticks and never aborts the application.
- `Health` runs every `HealthCheckInterval` (default `5s`). A non-nil error increments a consecutive failure counter; reaching `HealthFailureThreshold` (default `3`) consecutive failures sets `ErrAppUnhealthy`, cancels the app `Context` for graceful exit, and (in daemon mode) the supervisor restarts the worker through its normal policy/backoff. A successful check resets the failure counter and clears `LastHealthError`.
- Readiness/health snapshots are sent to the supervisor over the control channel after `Ready`/each health tick, so the state file reflects `ready`, `healthy`, `last_ready_error`, and `last_health_error`.
- A service that ignores `Context` cannot exit gracefully on a health failure or signal.

Snapshot the latest results at any time (thread-safe; zero value when no service is attached):

```go
status := cli.ServiceStatus() // app.ServiceStatus
// status.Ready
// status.Healthy
// status.LastReadyError
// status.LastHealthError
// status.CheckedAt
```

### Daemon State File (schema v2)

The supervisor atomically writes `<pidfile>.state.json` using a same-directory temp file, `fsync`, mode `0644`, and `rename`, with UTC timestamps:

```json
{
  "schema_version": 2,
  "app_name": "myapp",
  "supervisor_pid": 12345,
  "worker_pid": 12346,
  "status": "running",
  "ready": true,
  "healthy": true,
  "restart_count": 1,
  "last_ready_error": "",
  "last_health_error": "",
  "last_exit_error": "exit status 1",
  "last_exit_at": "2026-01-02T03:04:05Z",
  "last_started_at": "2026-01-02T03:04:06Z",
  "last_heartbeat_at": "2026-01-02T03:04:11Z",
  "updated_at": "2026-01-02T03:04:11Z"
}
```

`DaemonState` fields:

| Field | JSON key | Type | Meaning |
|-------|----------|------|---------|
| `SchemaVersion` | `schema_version` | `int` | Schema version; writers always emit `2` |
| `AppName` | `app_name` | `string` | Application name |
| `SupervisorPid` | `supervisor_pid` | `int` | Supervisor process PID |
| `WorkerPid` | `worker_pid` | `int` | Current worker PID (`0` when no worker is running) |
| `Status` | `status` | `string` | `starting`, `running`, `backoff`, `stopping`, `stopped`, or `crash-loop` |
| `Ready` | `ready` | `bool` | Latest readiness result from the worker |
| `Healthy` | `healthy` | `bool` | Latest health result from the worker |
| `RestartCount` | `restart_count` | `uint64` | Number of worker exits/restarts observed by this supervisor |
| `LastReadyError` | `last_ready_error` | `string` | Latest readiness failure (`omitempty`) |
| `LastHealthError` | `last_health_error` | `string` | Latest health failure (`omitempty`) |
| `LastExitError` | `last_exit_error` | `string` | Last worker exit error or reason (`omitempty`; e.g. `worker exited cleanly`, heartbeat timeout) |
| `LastExitAt` | `last_exit_at` | `time.Time` | Time of the last worker exit (`omitempty`) |
| `LastStartedAt` | `last_started_at` | `time.Time` | Time the current/last worker started (`omitempty`) |
| `LastHeartbeatAt` | `last_heartbeat_at` | `time.Time` | Time the last control message/heartbeat was received (`omitempty`) |
| `UpdatedAt` | `updated_at` | `time.Time` | Time this snapshot was written |

State transitions and persistence:

- Supervisor start: `status=starting`, `ready=false`, `healthy=false`, `restart_count=0`.
- Worker started: `status=running`, `worker_pid`, `last_started_at`, `ready=false`, `healthy=false`, cleared ready/health errors, `last_heartbeat_at=now`.
- Worker start failure: `status=backoff`, `worker_pid=0`.
- Control messages: `status` updates `ready`/`healthy`/errors; any message refreshes `last_heartbeat_at`.
- Worker exit: `worker_pid=0`, `restart_count++`, `last_exit_at`, `last_exit_error`. Policy-disallowed restart sets `status=stopped`; crash-loop sets `status=crash-loop`; otherwise `status=backoff`.
- Stopping: `status=stopping` unless the state is already `stopped`, `crash-loop`, or being preserved.
- Graceful shutdown removes the state file only when `supervisor_pid` still equals the supervisor's PID; crash-loop preserves the file for diagnosis.

Read it with:

```go
state, err := cli.State()                          // uses the daemon's resolved PID file
state, err := app.LoadDaemonState("/path/app.pid") // explicit PID file path
```

`LoadDaemonState` returns an error when the PID file path is empty, the state file is missing or unreadable, the JSON is invalid, `schema_version != 2` (only schema version `2` is accepted; missing, `0`, `1`, `3` and negative values are rejected), or `supervisor_pid <= 0`.

### Deployment Boundary

This is an **embedded single-machine supervisor**, not a general-purpose process manager:

- The supervisor supervises its worker. It does **not** supervise itself or survive host-level failures.
- If the supervisor is killed (OOM, `SIGKILL`, crash), the worker detects its parent change and exits; nothing restarts the supervisor.
- For supervision of the supervisor itself, boot-time startup, and host-level recovery, use systemd (`Restart=always`, `WatchdogSec`), a container restart policy, or external monitoring. Stale PID files are cleaned on the next `start`.
- It provides one worker per application instance on one machine; it does not implement cluster scheduling, multi-replica coordination, or zero-downtime rolling upgrades.

---

## Environment Files (`.env`)

### Explicit Loading Semantics

The `app` package no longer loads `.env` in `init`, so importing it has no environment side effects. Env loading happens explicitly when an `App`/`Daemon` is constructed:

- `New` and `NewDaemon` load `Config.EnvFile` once during construction. The default is `".env"`; `WithoutEnv()` disables loading (`EnvFile = ""`); `WithEnvFile` loads a custom path once.
- A missing file is ignored silently; when the file exists, load/parse failures only log a warning and never block startup.
- Existing process environment variables are overwritten by loaded values via `os.Setenv`.
- At runtime, the supervisor and foreground/worker event loops check the default `.env` every `EnvReloadInterval` (default `1s`): `env.HasEnv()` reports whether `.env` is newer than the last recorded load timestamp and `env.LoadDefault(now)` reloads it. A custom `WithEnvFile` path is loaded only once at construction.

### Format

```ini
# comment
; comment
-- comment
// comment

APP_NAME   = myapp
export APP_URL = http://example.com?a=1&b=2
APP_STATUS = 1
APP_OPEN   = true
APP_PRICE  = 10.05
APP_EMPTY  =
APP_QUOTED = "line1\nline2"
APP_SINGLE = 'literal $value'
```

Rules:

- Blank lines are ignored; lines starting with `#`, `;`, `--`, or `//` are comments.
- Lines may start with `export ` (the prefix is stripped; `export` with no assignment is an error).
- A non-empty non-comment line must contain `=`; anything else is a parse error.
- Keys are trimmed and must match `[A-Za-z_][A-Za-z0-9_]*`.
- Unquoted values have only their surrounding whitespace trimmed; interior spaces and `=` characters are preserved verbatim. For example, `EQ_SPACE_KEY = val1 = val2 = val3` sets `EQ_SPACE_KEY` to `val1 = val2 = val3`.
- Empty values (`KEY=`) are valid and set the variable to the empty string.
- Double-quoted values support Go-style escapes via `strconv.Unquote`; single-quoted values are taken literally except `\'` which yields `'`. Unterminated quotes or trailing content after a closing quote are errors.
- Duplicate keys are applied in file order, so the last value wins.
- **Atomic parsing** — the entire file is parsed and validated before any `os.Setenv` call; if any line is invalid, `Load`/`LoadDefault` returns an error and no variable from that file is applied.
- Parsing and `loadTime` access are protected by a `sync.Mutex`; `HasEnv`, `CheckDefault`, `Load`, and `LoadDefault` are safe for concurrent use.

### API

```go
import (
	"time"

	"github.com/kovey/cli-go/v2/env"
)

name, err := env.Get("APP_NAME")        // string, or ErrKeyNotFound when unset
status, err := env.GetInt("APP_STATUS") // int
price, err := env.GetFloat("APP_PRICE") // float64
open, err := env.GetBool("APP_OPEN")    // bool (strconv.ParseBool)

err = env.Load("./config.env")     // load a specific file (does not update .env reload time)
err = env.LoadDefault(time.Now())  // load ".env" atomically and record the load timestamp
changed := env.HasEnv()            // ".env" exists and its mtime is newer than the last load
exists := env.CheckDefault()       // ".env" exists as a regular file
```

Constants: `env.Default` (`".env"`), `env.ErrKeyNotFound` (the single not-found error sentinel). An empty file returns `nil` from `Load`/`LoadDefault`, and a missing file returns an error without changing the environment.

### Configuration Environment Variables

| Variable | Constant | Purpose | Default |
|----------|----------|---------|---------|
| `APP_NAME` | `env.APP_NAME` | Fallback application name when the constructor name is empty | — (required if name is empty) |
| `DEBUG_LEVEL` | `env.DEBUG_LEVEL` | Debug level applied when non-empty; when empty the framework does not call `SetDebugLevel`, preserving the level set by the program | — |
| `DEBUG_SHOW_FILE` | `env.DEBUG_SHOW_FILE` | Integer passed to debug-go `SetFileLine` when parseable | — |
| `DEBUG_ASYNC_OPEN` | `env.DEBUG_ASYNC_OPEN` | Enables `ServBase` async logging when set to exactly `On` | off |
| `LOG_DIR` | `env.LOG_DIR` | Async log output directory; empty disables async logging | — |
| `LOG_MAX` | `env.LOG_MAX` | Async log buffer max size | `10240` when unset or `0` |
| `PID_FILE` | `env.PID_FILE` | Custom PID file path used by `ServBase.PidFile` | `<cwd>/<appname>.run.pid` |

---

## Terminal Output

### Table Rendering

```go
import (
	"os"

	"github.com/kovey/cli-go/v2/gui"
)

table := gui.NewTable()
table.Add(0, "ID")
table.Add(0, "Name")
table.Add(1, "1")
table.Add(1, "Kovey")
table.Show()          // writes to os.Stdout
table.ShowTo(os.Stdout) // writes to an explicit writer
```

Output:

```
┌──┬─────┐
│ID│ Name│
├──┼─────┤
│ 1│Kovey│
└──┴─────┘
```

Cell text is left-aligned within the column with a one-space inset before the text when the column is wider than that cell (extra width goes after the text); the widest cell fills the column with no extra padding. Borders are drawn with box-drawing characters; Chinese characters and Chinese punctuation count as display width `2`.

Table API:

| Method | Description |
|--------|-------------|
| `NewTable() *Table` | Create a table. |
| `Add(rowIndex int, text string)` | Add an uncolored cell to a row (auto-creates the row when `rowIndex == len(rows)`). |
| `AddColor(rowIndex int, text string, c color.Color)` | Add a colored cell; supported colors include `color.Color_Blue`, `color.Color_Cyan`, `color.Color_Green`, `color.Color_Magenta`, `color.Color_Red`, `color.Color_White`, `color.Color_Yellow` (from `github.com/kovey/debug-go/color`). |
| `AddInt(rowIndex, data int)` | Add an integer cell. |
| `AddAny(rowIndex int, data any)` | Add a cell formatted with `%v`. |
| `AddRow(row *Row)` | Add a pre-built row. |
| `Show()` | Adjust column widths and print the table to `os.Stdout`. |
| `ShowTo(w io.Writer)` | Adjust column widths and print the table to `w` (`nil` falls back to `os.Stdout`). |

### Colorized Status Lines

Writer-aware functions:

```go
gui.PrintlnTo(w, "left", " ", "right")           // raw three-part line
gui.PrintlnNormalTo(w, "left", "right")          // left + padded middle + right
gui.PrintlnOkTo(w, "build completed")            // green text and right-aligned green [ok]
gui.PrintlnFailureTo(w, "build failed")          // red text and right-aligned red [failure]
```

Compatibility wrappers writing to `os.Stdout`:

```go
gui.Println("left", " ", "right")
gui.PrintlnNormal("left", "right")
gui.PrintlnOk("build completed")
gui.PrintlnFailure("build failed")
```

- `PrintlnOkTo`/`PrintlnFailureTo` (and the non-`To` variants) take a format string and arguments.
- `Middle(left, right string)` pads using the terminal width of stdin (`term.GetSize`), falling back to a single space when the width is unavailable; `PrintlnNormalTo` uses the same padding.
- `Background()` switches line output to emit a leading and trailing `\r\n` around each line.
- All `*To` functions fall back to `os.Stdout` when passed a `nil` writer.

### Text Wrapping (`Wrap`)

`gui.Wrap` splits data into rune-based columns and exposes the result to external packages:

```go
w := gui.NewWrap("abcdefghij", 4, gui.Position_Left_Up)

lines := w.Lines() // []string{"abcd", "efgh", "ij"}
cols := w.Columns() // []*gui.Column; each Column exposes Data and Len
fmt.Println(lines, len(cols), cols[0].Data)
```

| Method | Description |
|--------|-------------|
| `NewWrap(data string, weight int, pos Position) *Wrap` | Create a wrapper; `weight` is the max runes per column |
| `Columns() []*Column` | Build (or rebuild) and return the wrapped columns without accumulating duplicates |
| `Lines() []string` | Return the `Data` of each wrapped column in order |
| `Weight` | Max runes per column; `Weight <= 0` is treated as `1` and never panics |

Column positions are adjusted for `Position_Left_Up`, `Position_Right_Up`, `Position_Up`, `Position_Left_Down`, `Position_Right_Down`, and `Position_Down` across wrapped segments.

---

## Logger / Output / Clock Injection

`Config` (and the functional options) allow each app instance to inject its own logger, output writers and clock:

```go
type Logger interface {
	Info(format string, args ...any)
	Warn(format string, args ...any)
	Error(format string, args ...any)
}
```

- The default adapter (`Config.Logger == nil`) forwards `Info`/`Warn`/`Error` to `debug.Info`/`debug.Warn`/`debug.Erro` from `github.com/kovey/debug-go/debug`.
- Daemon lifecycle logs (startup/stop, restarts, health/ready transitions, control-channel warnings, policy/crash-loop) go through the injected `Logger`.
- CLI output — help/usage, version table, success/failure status lines, start/stop progress — goes through `Config.Output` (default `os.Stdout`) using the writer-aware `gui.Println*To` functions and `Table.ShowTo`.
- `Config.ErrorOutput` (default `os.Stderr`) stores the error output target for the instance.
- `SetDebugLevel` and the `DEBUG_LEVEL`/`DEBUG_SHOW_FILE` env vars still configure debug-go's process-wide state.

Example:

```go
type myLogger struct{}

func (myLogger) Info(format string, args ...any)  {}
func (myLogger) Warn(format string, args ...any)  {}
func (myLogger) Error(format string, args ...any) {}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

var out, errOut bytes.Buffer
cli := app.New("hello",
	app.WithLogger(myLogger{}),
	app.WithOutput(&out),
	app.WithErrorOutput(&errOut),
	app.WithClock(fixedClock{now: time.Now()}),
)
```

Multiple apps in the same process keep independent command lines, contexts, loggers and output writers; there is no package-level command-line state.

---

## Project Structure

```
cli-go/
├── app/
│   ├── app.go                  # App/AppInterface capability interfaces, New, CleanFlag
│   ├── options.go              # Config, DaemonConfig, DefaultConfig, Option constructors, Clock
│   ├── logger.go               # Logger interface and default debug-go adapter
│   ├── output.go               # Per-instance output writers and status helpers
│   ├── server.go               # ServInterface, ServBase defaults and Health/Ready no-ops
│   ├── flag.go / flags.go      # Flag values/accessors, Type* constants, flag tree
│   ├── flags_typed.go          # GetString/GetInt/GetBool/GetFloat safe getters
│   ├── command_line.go         # Per-instance CommandLine registration and validation
│   ├── command_line_parse.go   # Argument parsing (flags, positionals, help), Parse/ErrHelpRequested
│   ├── help.go / help_arg.go / help_command.go  # Help rendering
│   ├── daemon.go               # Daemon struct, construction, env file load, built-in registration
│   ├── daemon_flags.go         # AppInterface flag registration, Get/Arg
│   ├── daemon_options.go       # Built-in command names and sentinel errors
│   ├── daemon_commands.go      # start/reload/stop/kill/restart/help dispatch, Run/RunContext
│   ├── daemon_process.go       # Service lifecycle, signals, startup readiness handshake
│   ├── daemon_shutdown.go      # runService, panic recovery, shutdown ordering, child wait
│   ├── daemon_supervisor.go    # Supervisor loop, worker start/stop/state persistence
│   ├── daemon_supervisor_control.go  # Control message handling and heartbeat watchdog
│   ├── daemon_restart.go       # Backoff/jitter/policy/window/crash-loop decisions
│   ├── control.go              # Control message protocol and worker client
│   ├── control_server.go       # Unix socket control server (dir 0700, sock 0600)
│   ├── daemon_child.go         # RunChild panic/backoff loop and child tracking
│   ├── daemon_state.go         # DaemonState schema v2, LoadDaemonState, Daemon.State
│   ├── pidfile.go              # Atomic PID records with sid identity, cleanup, signaling
│   ├── health.go               # HealthInterface, ReadyInterface, ServiceStatus
│   ├── worker_parent.go        # Background worker parent-process watch
│   ├── usage_detect.go         # Detects embedded ServBase default Usage
│   ├── run_time.go             # Runtime helpers
│   └── *_test.go               # Unit, reliability, control, policy, shutdown, typed, fuzz-seed tests
├── env/
│   ├── env.go                  # Atomic .env parser and typed accessors (mutex-protected)
│   ├── field.go                # Environment variable name constants
│   ├── doc.go
│   └── *_test.go               # Parser, concurrency, fuzz-seed tests
├── gui/
│   ├── table.go / row.go / column.go       # Table rendering, Show/ShowTo
│   ├── border.go / border_chars.go         # Borders and width helpers
│   ├── wrap.go                             # Text wrapping with Columns()/Lines()
│   ├── term.go                             # Status lines and writer variants
│   ├── doc.go
│   └── *_test.go
├── util/
│   ├── util.go                 # Paths, file check, go-run detection, time units
│   └── util_test.go
├── examples/
│   ├── 01-basic/main.go        # Flags, subcommands, hierarchical flags
│   └── 02-daemon/
│       ├── main.go             # Daemon mode with start/reload/stop
│       └── e2e_test.go         # Real-binary daemon E2E test
├── .github/workflows/test.yml  # CI: vet, test, race, coverage >=70%, examples build, daemon E2E
├── coverage/                   # Local coverage output directory (gitignored)
├── go.mod / go.sum
├── LICENSE
└── README.md
```

---

## Running the Examples

Both examples are separate Go modules with a `replace` pointing at the repository root, and both `main` functions handle returned errors with `os.Exit(1)`.

### 01-basic

```bash
cd examples/01-basic
go run main.go --name=myapp --count=5 --verbose
go run main.go create --path=/tmp/config --type=json
go run main.go create build --to-user=admin
go run main.go create help
```

### 02-daemon

```bash
cd examples/02-daemon
go build -o mydaemon
./mydaemon start --daemon
cat mydaemon.run.pid           # e.g. 12345-12346-12345-12346 (supervisor-worker-supervisorSid-workerSid)
cat mydaemon.run.pid.state.json
./mydaemon reload
./mydaemon stop
```

The daemon example builds a real binary because daemon mode cannot be launched through `go run`. Its `main` exits with a non-zero status when `Run` returns an error. The PID file is `<cwd>/mydaemon.run.pid` (app name `mydaemon`).

End-to-end test (builds the example binary and verifies `start --daemon` → schema v2 state `ready` + heartbeat → `reload` → `stop` cleanup; skipped on Windows):

```bash
cd examples/02-daemon && go test ./... -count=1
```

---

## Testing & CI

```bash
go test ./... -count=1
go vet ./...
go test -race ./... -count=1
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
```

The examples are separate Go modules (`examples/01-basic`, `examples/02-daemon`, each with a `replace` pointing at the repository root), so root-level `go test ./...` covers `app`, `env`, `gui`, and `util`. Total statement coverage is currently about 91%, above the repository's 70% gate.

Fuzz targets ship with seed corpora that run as ordinary tests; fuzzing itself can be run explicitly:

```bash
# Seed corpus runs under normal go test (fast)
go test ./app -run='^FuzzCommandLineParse$' -count=1
go test ./env -run='^FuzzEnvContent$' -count=1

# Optional timed fuzzing
go test ./app -run='^$' -fuzz=FuzzCommandLineParse -fuzztime=10s
go test ./env -run='^$' -fuzz=FuzzEnvContent -fuzztime=10s
```

CI (`.github/workflows/test.yml`) runs on pushes and pull requests to `master`/`main` for Go `1.23` and `1.24`, executing:

```bash
go mod download
go vet ./...
go test ./... -v -cover -coverprofile=coverage.out
go test ./... -race -count=1
go tool cover -func=coverage.out
# Coverage threshold check: total must be >= 70%
(cd examples/01-basic && go build ./...)
(cd examples/02-daemon && go build ./...)
cd examples/02-daemon && go mod download && go test ./... -count=1
```

---

## Migration Guide (v1 → v2)

v2.0.0 completely removes the v1 compatibility layer: the v2 names are the only public definitions, there are no alias definitions, no global command-line singletons, no legacy constructor modes, no package-level duration/health/parent fallbacks, and no readers for old PID files or old daemon-state schema versions. Existing v1 code must be migrated to the v2 API and strict semantics below.

### Module Path and Imports

Under Go's semantic import versioning rules, a module released at major version v2+ must carry the major version suffix in its module path. The v2 module path is therefore `github.com/kovey/cli-go/v2`, while v1 remains at the un-suffixed module path `github.com/kovey/cli-go`.

Update the module requirement:

```go
require github.com/kovey/cli-go/v2 v2.0.0
```

Update every import to the `/v2` module path:

```go
import (
	"github.com/kovey/cli-go/v2/app"
	"github.com/kovey/cli-go/v2/env"
	"github.com/kovey/cli-go/v2/gui"
	"github.com/kovey/cli-go/v2/util"
)
```

The GitHub repository URL itself stays `github.com/kovey/cli-go` (links on GitHub do not carry the `/v2` module suffix).

### Removed v1 Names and Behaviors

| Removed v1 name / behavior | v2 replacement |
|----------------------------|------------------|
| `TYPE_STRING`, `TYPE_INT`, `TYPE_BOOL`, `TYPE_FLOAT` | `TypeString`, `TypeInt`, `TypeBool`, `TypeFloat` defined in `app/flag.go` |
| `Ko_Command_Start`, `Ko_Command_Reload`, `Ko_Command_Stop`, `Ko_Command_Kill`, `Ko_Command_Restart`, `Ko_Command_Daemon`, `Ko_Command_Help` | `CommandStart`, `CommandReload`, `CommandStop`, `CommandKill`, `CommandRestart`, `CommandDaemon`, `CommandHelp` |
| `Ko_Cli_Daemon_Background` | `DaemonBackgroundEnv` |
| `Err_App_Init`, `Err_App_Run`, `Err_Not_Restart`, `Err_App_Process_Exit_Unexpected`, `Err_App_Unhealthy`, `Err_App_Parent_Exited`, `Err_App_CrashLoop` | `ErrAppInit`, `ErrAppRun`, `ErrNotRestart`, `ErrAppProcessExitUnexpected`, `ErrAppUnhealthy`, `ErrAppParentExited`, `ErrAppCrashLoop` |
| `Err_Key_Not_Found` | `env.ErrKeyNotFound` (the single sentinel definition) |
| `Clean_Default`, `Clean_Help`, `Clean_Version` | `CleanDefault`, `CleanHelp`, `CleanVersion` |
| `NewApp(name)` | `New(name, opts...)` |
| `NewDaemonWithOptions(name, opts...)` and zero-config `NewDaemon(name)` | `NewDaemon(name, opts...)` always built from `DefaultConfig()` plus options |
| `CleanCommandLine(bool)` (deprecated) | `CleanCommandLineWith(CleanFlag)` |
| `ParseE(args)` | `Parse(args) error` (returns `ErrHelpRequested` for help) |
| package-level `Usage`, `commandLine`, `PrintDefaults()`, `GetHelp()` | per-instance `CommandLine.PrintDefaults()`, `CommandLine.Help()`, `SetUsage(...)`, and `SetServ` wiring; `ServBase.Usage` is a no-op default |
| package-level `daemonStartTimeout`, `daemonStartKillWait`, `daemonStopTimeout`, `daemonHealthCheckInterval`, `daemonHealthFailureThreshold`, `workerParentPollInterval`, `getParentPid` | `DaemonConfig` fields (`StartTimeout`, `StopTimeout`, `HealthCheckInterval`, `HealthFailureThreshold`, `ParentPollInterval`), constants, and the unexported `Daemon.parentPID` test hook |
| legacy PID 1/2/3-segment or zero-sid records and `sid <= 0` liveness fallback | strict 4-segment `supervisor-worker-supervisorSid-workerSid` with positive supervisor sid (and positive worker sid when worker > 0); old/invalid files return `errInvalidPidFile` and are cleaned as stale |
| daemon state schema 0/1 compatibility reads | only `schema_version == 2` is accepted; missing, 0, 1, 3, and negative values are rejected |
| env legacy per-`=` split/trim/rejoin in unquoted values | trim surrounding whitespace only; preserve interior spaces and `=` characters verbatim |
| legacy bool constructor mode and zero-config fallback | removed; `New` and `NewDaemon` always use `DefaultConfig()` + options with fully isolated per-instance configuration |
| `app/compat_names.go` alias layer | removed; the primary v2 names are the only definitions |

### Behavior Changes

- **Error returns instead of process termination** — `CommandLine.Parse` returns `error`; help returns `ErrHelpRequested` (and `RunContext` treats it as `nil`). `Daemon.Run`/`RunContext` return errors instead of calling `os.Exit`; library code contains no `os.Exit`. Callers (e.g. `main`) own exit codes.
- **No `.env` init side effect** — importing `github.com/kovey/cli-go/v2/app` does not load `.env`. Loading happens in `New`/`NewDaemon` according to `Config.EnvFile` (default `.env`; `WithoutEnv()` disables it) and is reloaded at runtime when the default `.env` changes. Load failures warn and never block startup.
- **Atomic `env.Load`** — parsing/validation completes before applying; an invalid line means no variable from that file takes effect. Supports `export`, single/double-quoted values, key validation, duplicate-key last-wins, and mutex-protected concurrent access; non-quoted values preserve interior spaces and `=`.
- **Bare service readiness/health default** — a non-nil service that does not implement `ReadyInterface`/`HealthInterface` is considered `ready=true`/`healthy=true` (services embedding `ServBase` use the no-op callbacks). When no service is attached, status remains zero.
- **Strict PID identity** — records are always written as `supervisor-worker-supervisorSid-workerSid`; liveness requires the PID to be alive and the recorded session id to be positive and equal to the current `Getsid(pid)`. Invalid or reused records are cleaned as stale and never signaled.
- **Strict state schema v2** — the state file writes `schema_version: 2` and readers accept only version `2`. Graceful stop cleans up the state file (when owned), while crash-loop preserves it for diagnosis.
- **Shutdown ordering** — context cancellation happens before waiting for `RunChild` goroutines (bounded by `ShutdownTimeout`), and `AsyncLogClose` runs after child goroutines have stopped; the control-channel exit reason is sent during shutdown.

---

## What's New in v2.0.0

v2.0.0 is the single v2 release: it ships the P0–P2 architecture refactor, the complete removal of the v1 compatibility layer, and the Linux session-id build fix.

### P0 — Correctness and embeddability

- Per-instance `Options`/`Config` (`DefaultConfig`, `Config`, `DaemonConfig`, functional options) with isolated `CommandLine`/help/context per app instance; multiple apps can run in one process.
- Removed all library `os.Exit`: `Parse`/`ParseE` return errors (`ErrHelpRequested`), `Run`/`RunContext` return errors; examples handle exit codes in `main`.
- Fixed shutdown ordering and child-goroutine reclamation: cancel context → wait `RunChild` with timeout → close async logging.
- Supervisor ↔ worker Unix socket control channel (`hello`/`heartbeat`/`status`/`exit`), readiness handshake waiting for PID liveness + state `ready==true`, heartbeat watchdog killing and restarting a silent worker, and health/readiness synced to state.

### P1 — Reliability and configurability

- PID session identity (`sid`) with PID-reuse detection, enforced under the strict 4-segment PID format (legacy PID files are rejected and cleaned as stale; see the migration guide).
- Configurable timeouts, backoff, jitter, restart policies (`RestartAlways`/`RestartOnFailure`/`RestartNever`), restart window limit and crash-loop detection/preservation.
- Daemon state schema v2 with lifecycle status, ready/healthy/error/heartbeat fields and atomic writes; `LoadDaemonState`/`Daemon.State`, strictly accepting `schema_version == 2`.
- Injectable `Logger` (default debug-go adapter), `Output`/`ErrorOutput`, and `Clock`; writer-aware `gui` output functions (`Println*To`, `Table.ShowTo`).

### P2 — API and engineering polish

- `AppInterface` composed from small capability interfaces while preserving all existing methods; safe typed getters (`GetString`/`GetInt`/`GetBool`/`GetFloat`), the primary v2 names (`Type*`/`Command*`/`ErrApp*`), and `New`/`RunContext`.
- Atomic `.env` parsing with `export`, quotes/escapes, key validation, duplicate-key last-wins, mutex-protected state and no `app` package `init` side effects.
- `gui.Wrap` exposes `Columns()`/`Lines()` (safe for `Weight <= 0`); fuzz seed tests for flag and env parsing; real-binary daemon E2E test; CI adds race, coverage threshold (>=70%), example builds and daemon E2E.

### v1 Compatibility Layer Fully Removed

- Deleted the alias layer (`app/compat_names.go`) and moved every primary v2 name to its single canonical definition: `Type*` flag types, `Command*` built-in commands, `DaemonBackgroundEnv`, `ErrApp*` error sentinels, `CleanDefault`/`CleanHelp`/`CleanVersion`, and `env.ErrKeyNotFound`.
- Removed all obsolete v1 public APIs (old constructors/modes, deprecated cleaner, error-returning parse alias, package-level command-line globals, and name aliases); the removed-name mapping is in the migration table above.
- Removed behavior compatibility: `Daemon` no longer has a legacy flag or zero-config path; `New`/`NewDaemon` always build on `DefaultConfig` + options. All package-level mutable timeout/health/parent fallbacks were replaced by `DaemonConfig` fields, constants, and the unexported `Daemon.parentPID` test injection hook, so instances are isolated even in one process.
- Removed v1 persistence/syntax compatibility: PID files require 4 segments with positive session ids; daemon state accepts only `schema_version == 2`; unquoted `.env` values keep interior spaces and `=` and only trim surrounding whitespace.

### Linux Build Fix

- Fixed the Linux CI compile failure (`undefined: syscall.Getsid` in `app/pidfile.go`): `processSessionID` now uses the cross-platform `golang.org/x/sys/unix.Getsid`, and `golang.org/x/sys` (already present in `go.mod`/`go.sum`) is now declared as a direct dependency.

### Repository and Documentation Migration

- Migrated all packages, tests, and examples (`app`, `env`, `gui`, `util`, `examples/01-basic`, `examples/02-daemon`) to the v2 names and strict semantics; added coverage for old PID formats being rejected/cleaned, invalid schema versions (0/1/3/missing) being rejected, zero/negative sid rejection, and instance-isolated config injection.
- Rewrote the README for v2.0.0 with the primary API reference, strict PID/state/env rules, updated examples and project structure, and the removed-v1-name table above.
- Verification gates pass: `gofmt`, `go test ./... -count=1`, `go vet ./...`, `go test -race ./... -count=1`, example builds, `examples/02-daemon` E2E, coverage ≥ 70%, and standards checks.

---

## License

Apache 2.0 — see [LICENSE](LICENSE)
