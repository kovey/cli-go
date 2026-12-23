# cli-go

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.23-00ADD8?style=flat&logo=go)](https://go.dev/)
[![Test](https://github.com/kovey/cli-go/actions/workflows/test.yml/badge.svg)](https://github.com/kovey/cli-go/actions/workflows/test.yml)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![Version](https://img.shields.io/badge/version-v1.4.0-blue.svg)](https://github.com/kovey/cli-go/releases)

An embedded framework for single-machine Go CLI applications: hierarchical subcommands and typed flags, help and version output, `.env` configuration, terminal rendering, and a built-in lightweight supervisor for daemon mode.

---

## Features

- **Hierarchical subcommands** — positional commands nested arbitrarily deep, with flags scoped per level
- **Short & long flags** — typed values (string, int, float, bool) and presence-only flags
- **Help & version output** — `-h`/`--help`, `help`, `help <command>`, `-v`/`--version`
- **Built-in daemon lifecycle** — launcher → supervisor → worker, atomic `supervisor-worker` PID file, startup readiness handshake, exponential-backoff restarts, graceful stop with timeout and `SIGKILL` process-group fallback, stale/corrupt PID cleanup
- **Optional Health/Ready callbacks** — `HealthInterface`, `ReadyInterface`, and a thread-safe `ServiceStatus` snapshot
- **Worker parent-process watch** — a background worker notices when its supervisor/parent is gone and exits gracefully
- **Daemon state file** — atomic `<pidfile>.state.json` written by the supervisor and readable via `app.LoadDaemonState` / `cli.State()`
- **`.env` loading** — comments, `key=value` pairs, values containing `=`, and reloading when the file changes
- **Terminal tables & colorized status** — bordered tables with Chinese/full-width alignment, `PrintlnOk`/`PrintlnFailure`/`PrintlnNormal`
- **Optional async logging** — enabled with `DEBUG_ASYNC_OPEN=On` and `LOG_DIR`

---

## Requirements

- **Go 1.23+**

## Installation

```bash
go get -u github.com/kovey/cli-go
```

---

## Quick Start

```go
package main

import (
	"fmt"
	"os"

	"github.com/kovey/cli-go/app"
	"github.com/kovey/debug-go/debug"
)

type MyService struct {
	*app.ServBase
}

func (s *MyService) Flag(a app.AppInterface) error {
	a.FlagLong("name", "world", app.TYPE_STRING, "your name")
	return nil
}

func (s *MyService) Init(a app.AppInterface) error {
	return nil
}

func (s *MyService) Run(a app.AppInterface) error {
	name, _ := a.Get("name")
	fmt.Printf("Hello, %s!\n", name.String())
	return nil
}

func main() {
	cli := app.NewApp("hello")
	cli.SetDebugLevel(debug.Debug_Info)
	cli.SetServ(&MyService{})
	if err := cli.Run(); err != nil {
		debug.Erro("error: %s", err)
		os.Exit(1)
	}
}
```

```bash
$ go run main.go --name=Kovey
Hello, Kovey!
```

`Run` performs, in order:

1. Calls `ServInterface.Flag` so the service can register flags.
2. Parses `os.Args[1:]`.
3. Handles `-v`/`--version` in the foreground.
4. Dispatches the command: positional `start` (default), `reload`, `stop`, `kill`, `restart`, `help`, or a custom subcommand.
5. Runs the service lifecycle: apply debug env, `AsyncLog`, `Init`, a `Ready` callback, then `Run`.
6. On exit, closes async logging, cancels the app `Context`, and handles panics/errors.

CLI syntax notes:

- Positional subcommands must appear **before** flags: use `app create --path=/tmp`, not `app --path=/tmp create`.
- Long value flags use `--name=value` (the `=` form is required; `--name value` is rejected).
- Long presence flags use `--verbose`.
- Short value flags use `-n value` (a separate value token); short presence flags use `-v`.

---

## API Reference

### Application (`App`)

`app.NewApp(name)` creates an `*App`. An empty `name` falls back to the `APP_NAME` environment variable; if both are empty it panics. `App` embeds `*Daemon`, so methods such as `SetServ`, `Run`, `ServiceStatus`, `State`, `Pid`, and `PidString` are promoted onto `*App`.

`AppInterface` (the interface passed to service callbacks):

```go
type AppInterface interface {
	Get(names ...string) (*Flag, error)
	Name() string
	SetDebugLevel(t debug.DebugType)
	Flag(name string, def any, t Type, comment string, parents ...string)
	FlagLong(name string, def any, t Type, comment string, parents ...string)
	FlagNonValueLong(name string, comment string, parents ...string)
	FlagNonValue(name string, comment string, parents ...string)
	FlagArg(name string, comment string, parents ...string)
	Arg(index int, t Type) (*Flag, error)
	UsageWhenErr()
	CleanCommandLine(isCleanHelp bool) // deprecated
	CleanCommandLineWith(flags CleanFlag)
	RunChild(func(AppInterface))
	Context() context.Context
}
```

Common methods:

| Method | Description |
|--------|-------------|
| `Get(names ...string) (*Flag, error)` | Look up a registered flag by name path (e.g. `Get("name")`, `Get("create", "path")`, `Get("create", "build", "to-user")`). Returns an error if not registered. |
| `Arg(index int, t Type) (*Flag, error)` | Return the positional argument at `index`; returns an error when the index is out of range. |
| `Name() string` | Application name passed to `NewApp` (or `APP_NAME`). |
| `Context() context.Context` | Context canceled on shutdown signals, when `Run` returns, on a health-check failure, or when a background worker's parent disappears. Long-running services should wait on `Context().Done()` and return cleanly. |
| `SetDebugLevel(t debug.DebugType)` | Set the debug-go log level. |
| `UsageWhenErr()` | If set, calls `serv.Usage()` when `Run` returns an error. |
| `CleanCommandLineWith(flags CleanFlag)` | Clear all registered/parsed flags on the global command line, then re-register built-in version flags unless `Clean_Version` is set and built-in help flags unless `Clean_Help` is set (`Clean_Default` = 0, `Clean_Help` = 1, `Clean_Version` = 2). |
| `CleanCommandLine(isCleanHelp bool)` | Deprecated. Clears the command line and re-registers help flags only when `isCleanHelp` is false (version flags are not re-registered). Prefer `CleanCommandLineWith`. |
| `RunChild(call func(AppInterface))` | Run `call` asynchronously in a loop; a normal return ends it, while a panic is recovered and retried with exponential backoff (5s initial, 60s max) until it succeeds or `Context` is canceled. Used by `ServBase.AsyncLog`. |

Additional methods on `*App`/`*Daemon`:

| Method | Description |
|--------|-------------|
| `SetServ(serv ServInterface)` | Attach the service implementation (also wires the `Usage` function to `serv.Usage`). |
| `Run() error` | Run the application (parsing, command dispatch, lifecycle). |
| `Pid() int` / `PidString() string` | Current process PID and its `<pid>-<childPid>` string form. |
| `ServiceStatus() ServiceStatus` | Thread-safe snapshot of the latest readiness/health results (zero value when no service is attached). |
| `State() (*DaemonState, error)` | Read the daemon state file associated with the resolved PID file. |

### Service (`ServInterface`)

Implement `app.ServInterface`; embed `app.ServBase` for default implementations of most methods.

| Method | Signature | When it is called / what it does |
|--------|-----------|----------------------------------|
| `Flag` | `Flag(AppInterface) error` | Before argument parsing — register flags and subcommands here. |
| `Init` | `Init(AppInterface) error` | After parsing/dispatch and before `Ready`/`Run`. An error aborts startup with `Err_App_Init`. |
| `Run` | `Run(AppInterface) error` | Main application logic. |
| `AsyncLog` | `AsyncLog(AppInterface)` | Before `Init`; the `ServBase` implementation starts async logging when enabled. |
| `AsyncLogClose` | `AsyncLogClose(AppInterface)` | Deferred on service exit; the `ServBase` implementation closes async logging. |
| `Reload` | `Reload(AppInterface) error` | On `SIGUSR1` (hot reload). |
| `Panic` | `Panic(AppInterface)` | After a panic is recovered from `Run`. |
| `Usage` | `Usage()` | Usage/help output; also called on a `Run` error when `UsageWhenErr()` was set. |
| `PidFile` | `PidFile(AppInterface) string` | PID file path; the `ServBase` implementation uses `PID_FILE` or `<cwd>/<appname>.run.pid`. |
| `Version` | `Version() string` | Version shown by `-v`/`--version` (default `0.0.0`). |
| `Author` | `Author() string` | Author shown by `-v`/`--version` (default `kovey`). |

`ServBase` provides ready-to-use defaults for `Version`, `Author`, `PidFile`, `Flag`, `Reload`, `Panic`, `Usage`, `AsyncLog`, `AsyncLogClose`, plus no-op `Health`/`Ready` callbacks. `Init` and `Run` are **not** implemented by `ServBase` and must be provided by the service.

### Registering Flags

| Method | CLI form | Example |
|--------|----------|---------|
| `Flag(name, def, t, comment, parents...)` | short value: `-n value` | `a.Flag("n", 1, app.TYPE_INT, "count")` |
| `FlagLong(name, def, t, comment, parents...)` | long value: `--name=value` | `a.FlagLong("name", "default", app.TYPE_STRING, "name")` |
| `FlagNonValue(name, comment, parents...)` | short presence: `-v` | `a.FlagNonValue("v", "verbose")` |
| `FlagNonValueLong(name, comment, parents...)` | long presence: `--verbose` | `a.FlagNonValueLong("verbose", "verbose mode")` |
| `FlagArg(name, comment, parents...)` | positional subcommand/argument | `a.FlagArg("create", "create resource")` |

Short names must match `[a-zA-Z]+`; long names must match `[a-zA-Z][a-zA-Z-]*[a-zA-Z]`. Registering under a missing parent chain or a duplicate name logs a warning and is ignored.

#### Hierarchical parents

The variadic `parents` arguments scope a flag or positional command under preceding positional commands:

```go
// Root-level flags
a.FlagLong("name", "app", app.TYPE_STRING, "application name")

// Subcommand "create"
a.FlagArg("create", "create a resource")
a.FlagLong("path", "/tmp", app.TYPE_STRING, "output path", "create")

// Nested subcommand "create build"
a.FlagArg("build", "build the created resource", "create")
a.FlagLong("to-user", "admin", app.TYPE_STRING, "target user", "create", "build")
```

```bash
$ ./app create --path=/tmp
$ ./app create build --to-user=kovey
```

Flag lookup first tries the current positional path and then falls back to root. Positional commands themselves must appear before flags in the argument list (for example `app create --path=/tmp`).

#### Flag Types

```go
app.TYPE_STRING // string value
app.TYPE_INT    // int value
app.TYPE_BOOL   // bool value (parsed with strconv.ParseBool)
app.TYPE_FLOAT  // float64 value
```

#### Retrieving Values

```go
name, err := a.Get("name")                    // root-level flag
path, err := a.Get("create", "path")          // hierarchical flag
user, err := a.Get("create", "build", "to-user")
arg, err := a.Arg(0, app.TYPE_STRING)         // first positional argument
```

`Flag` accessors:

| Method | Description |
|--------|-------------|
| `String() string` | String value, or the default when not supplied; for positional arguments returns the positional token. |
| `Int() int` | Integer value. |
| `Bool() bool` | Boolean value. |
| `Float() float64` | Float value. |
| `IsInput() bool` | True when the flag/argument was present on the command line. |

Notes:

- `Get` returns an error when the flag is not registered; `Arg` returns an error when the index is out of range.
- Default values are type-checked when the flag is registered (a mismatch panics).
- Typed accessors (`String`, `Int`, `Bool`, `Float`) panic on a type mismatch, or when a value flag was not supplied and has a nil default.
- Non-value flags (`FlagNonValue`, `FlagNonValueLong`) have no value; test them with `IsInput()`, not the typed accessors.

---

## Daemon Mode

### Process Model

```
$ ./myapp start --daemon
  launcher (foreground CLI process)
      │  spawns with setsid, KO_CLI_DAEMON_BACKGROUND=true,
      │  waits for the readiness handshake, then exits
      ▼
  supervisor process (setsid; owns PID file + state file, restarts worker)
      │  spawns with setsid (worker args omit --daemon)
      ▼
  worker process (setsid; runs AsyncLog → Init → Ready → Run,
                  handles signals, parent watch, and .env reload)
```

The launcher is the foreground process that reports startup success once the PID file records live supervisor and worker PIDs. After that handshake the launcher exits; the worker's parent is the supervisor.

Daemon mode requires a built binary: launching `--daemon` through `go run` is rejected because the launcher re-executes the binary path.

### Built-in Commands

| Command | Behavior |
|---------|----------|
| `start` | Run the service in the foreground. |
| `start --daemon` | Start background daemon mode: launcher → supervisor → worker, waiting for the readiness handshake. |
| `reload` | Send `SIGUSR1` to the supervisor (forwarded to the worker) or the worker; triggers `ServInterface.Reload`. |
| `stop` | Send `SIGTERM` to the supervisor (or the worker process group if the supervisor is gone), wait for all recorded PIDs to exit (30s timeout), then `SIGKILL` the process group; removes the PID file if still owned. |
| `kill` | Send `SIGKILL` to every live recorded PID's process group and remove the PID file if still owned. |
| `restart --daemon` | Stop the running instance and start it again as a daemon (`restart` without `--daemon` stops it and runs in the foreground). |
| `-v`, `--version` | Print a table with app name, `Version()`, and `Author()`. |
| `help`, `-h`, `--help`, `<command> help` | Show global or per-command help. |

### Reliability Guarantees and Invariants

- **PID file** — default `<cwd>/<appname>.run.pid`, overridable via `PID_FILE` or a custom `ServInterface.PidFile`. Written atomically with a same-directory temp file, `fsync`, mode `0644`, and `rename`. Normal content is `supervisor-worker`; legacy single-PID files are still parsed (worker may be absent/zero).
- **Stale/corrupt PID cleanup** — `start` removes stale or corrupt PID files before launching; `reload`/`stop`/`kill` clean stale/corrupt files and report the app as not running; the supervisor acquires the file exclusively and retries once after removing a stale/corrupt leftover.
- **Startup readiness handshake** — the launcher polls the PID file every `100ms` (printing progress dots) until both supervisor and worker PIDs are alive, with a `10s` timeout. It fails fast if the child exits; on timeout it sends `SIGTERM`, then `SIGKILL` after `500ms` if needed, and removes the PID file if owned.
- **Supervised restarts** — when the worker exits (error, panic, or normal return), the supervisor restarts it with exponential backoff: `1s` initial, doubled up to `30s`, reset to `1s` after a worker stayed up for at least `60s`. Worker startup failures also schedule a restart; a PID file write failure stops the supervisor.
- **Graceful stop** — on `SIGINT`/`SIGTERM` the supervisor cancels its context, sends `SIGTERM` to the worker process group, waits up to `25s`, then sends `SIGKILL` to the worker process group. On graceful shutdown it removes the PID file and state file only when still owned by its PID. The `stop` command waits up to `30s` for all recorded PIDs to disappear before force-killing process groups and removing the PID file if owned.
- **Signals** — both the foreground process and background worker handle `SIGINT`/`SIGTERM` (cancel the context for graceful shutdown), `SIGUSR1` (call `Reload`), and `SIGUSR2` (accepted; no worker-side action). The supervisor handles `SIGINT`/`SIGTERM` for shutdown and forwards `SIGUSR1`/`SIGUSR2` to the worker; if no worker is running, `SIGUSR1` triggers `Reload` directly.
- **`.env` reload** — the supervisor and the foreground/worker event loops check for `.env` changes every second and reload when the file's modification time is newer than the last load.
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

- `ServBase` provides no-op `Health` and `Ready` methods, so services embedding it are ready and healthy by default. Services that do not implement the interfaces skip the callbacks entirely and keep a zero-value status.
- `Ready` is called once right after `Init` succeeds, then on every health tick before `Health`. A failure sets `Ready=false` and records `LastReadyError`; it is retried on later ticks and never aborts the application.
- `Health` runs every `5s` (default). A non-nil error increments a consecutive failure counter; reaching `3` consecutive failures sets `Err_App_Unhealthy`, cancels the app `Context` for graceful exit, and (in daemon mode) the supervisor restarts the worker with its normal backoff. A successful check resets the failure counter and clears `LastHealthError`.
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

### Parent Process Watch (background worker only)

A background worker polls `os.Getppid()` once per second. When the parent PID changes (the supervisor disappeared), the worker logs a warning, sets `Err_App_Parent_Exited`, and cancels its `Context` so it can exit gracefully. Foreground applications do not enable this watcher.

### Daemon State File

The supervisor atomically writes `<pidfile>.state.json` using a same-directory temp file, `fsync`, mode `0644`, and `rename`, with UTC timestamps:

```json
{
  "app_name": "myapp",
  "supervisor_pid": 12345,
  "worker_pid": 12346,
  "restart_count": 1,
  "last_exit_error": "exit status 1",
  "last_exit_at": "2026-01-02T03:04:05Z",
  "last_started_at": "2026-01-02T03:04:06Z",
  "updated_at": "2026-01-02T03:04:06Z"
}
```

`DaemonState` fields:

| Field | JSON key | Meaning |
|-------|----------|---------|
| `AppName` | `app_name` | Application name. |
| `SupervisorPid` | `supervisor_pid` | Supervisor process PID. |
| `WorkerPid` | `worker_pid` | Current worker PID (`0` when no worker is running). |
| `RestartCount` | `restart_count` | Number of worker exits/restarts observed by this supervisor. |
| `LastExitError` | `last_exit_error` | Last worker exit error, or `worker exited cleanly` (`omitempty`). |
| `LastExitAt` | `last_exit_at` | Time of the last worker exit (`omitempty`). |
| `LastStartedAt` | `last_started_at` | Time the current/last worker started (`omitempty`). |
| `UpdatedAt` | `updated_at` | Time this snapshot was written. |

The file is written on supervisor start, on every worker start/stop/exit, and whenever the restart count changes. On graceful shutdown the supervisor removes the state file only if its `supervisor_pid` still equals its own PID.

Read it with:

```go
state, err := cli.State()                          // uses the daemon's resolved PID file
state, err := app.LoadDaemonState("/path/app.pid") // explicit PID file path
```

`LoadDaemonState` returns an error when the PID file path is empty, the state file is missing or unreadable, the JSON is invalid, or `supervisor_pid <= 0`.

Exported sentinel errors include `app.Err_App_Unhealthy` (health failure threshold reached) and `app.Err_App_Parent_Exited` (parent process changed); `app.Err_App_Init`, `app.Err_App_Run`, `app.Err_Not_Restart`, and `app.Err_App_Process_Exit_Unexpected` are also exported.

### Deployment Boundary

This is an **embedded single-machine supervisor**, not a general-purpose process manager:

- The supervisor supervises its worker. It does **not** supervise itself or survive host-level failures.
- If the supervisor is killed (OOM, `SIGKILL`, crash), the worker detects its parent change and exits; nothing restarts the supervisor.
- For supervision of the supervisor itself, boot-time startup, and host-level recovery, use systemd (`Restart=always`, `WatchdogSec`), a container restart policy, or external monitoring. Stale PID files are cleaned on the next `start`.
- It provides one worker per application instance on one machine; it does not implement cluster scheduling, multi-replica coordination, or zero-downtime rolling upgrades.

---

## Environment Files (`.env`)

The `app` package loads `.env` during package initialization (if present) and then reloads it whenever its modification time changes (checked every second while running). Existing process environment variables are overwritten by `.env` values via `os.Setenv`.

### Format

```ini
# comment
; comment
-- comment
// comment

APP_NAME   = myapp
APP_URL    = http://example.com?a=1&b=2
APP_STATUS = 1
APP_OPEN   = true
APP_PRICE  = 10.05
```

Blank lines are ignored, lines starting with `#`, `;`, `--`, or `//` are comments, and keys/values are trimmed. When a value contains `=`, the line is split on `=`, each part is trimmed, and the value parts are re-joined with `=` (so `http://example.com?a=1&b=2` is preserved). A non-empty line without `=` is a parse error.

### API

```go
import (
	"time"

	"github.com/kovey/cli-go/env"
)

name, err := env.Get("APP_NAME")        // string, or Err_Key_Not_Found when unset
status, err := env.GetInt("APP_STATUS") // int
price, err := env.GetFloat("APP_PRICE") // float64
open, err := env.GetBool("APP_OPEN")    // bool (strconv.ParseBool)

err = env.Load("./config.env")     // load a specific file (does not update .env reload time)
err = env.LoadDefault(time.Now())  // load ".env" and record the load timestamp
changed := env.HasEnv()            // ".env" exists and its mtime is newer than the last load
exists := env.CheckDefault()       // ".env" exists as a regular file
```

Constants: `env.Default` (`".env"`), `env.Err_Key_Not_Found`.

### Configuration Environment Variables

| Variable | Constant | Purpose | Default |
|----------|----------|---------|---------|
| `APP_NAME` | `env.APP_NAME` | Fallback application name when `NewApp("")` is used | — (required if name is empty) |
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
import "github.com/kovey/cli-go/gui"

table := gui.NewTable()
table.Add(0, "ID")
table.Add(0, "Name")
table.Add(1, "1")
table.Add(1, "Kovey")
table.Show()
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
| `Show()` | Adjust column widths and print the table. |

### Colorized Status Lines

```go
gui.PrintlnOk("build completed")    // green text and right-aligned green [ok]
gui.PrintlnFailure("build failed")  // red text and right-aligned red [failure]
gui.PrintlnNormal("left", "right")  // left text and right-aligned right text
```

- `PrintlnOk(format string, args ...any)` and `PrintlnFailure(format string, args ...any)` take a format string and arguments.
- `Middle(left, right string)` and `PrintlnNormal(left, right string)` pad using the terminal width of stdin (`term.GetSize`), falling back to a single space when the width is unavailable.
- `Println(left, middle, right string)` prints the three parts directly.
- `Background()` switches `Println` to emit a leading and trailing `\r\n` around each line.

---

## Project Structure

```
cli-go/
├── app/
│   ├── app.go                  # App/AppInterface, NewApp, CleanFlag
│   ├── server.go               # ServInterface, ServBase defaults
│   ├── flag.go / flags.go      # Flag values, Flag types, flag tree
│   ├── command_line.go         # CommandLine registration and validation
│   ├── command_line_parse.go   # Argument parsing (flags, positionals, help)
│   ├── help.go / help_arg.go / help_command.go  # Help rendering
│   ├── daemon.go               # Daemon struct, built-in command registration
│   ├── daemon_flags.go         # AppInterface flag registration, Get/Arg
│   ├── daemon_options.go       # Built-in command names and sentinel errors
│   ├── daemon_commands.go      # start/reload/stop/kill/restart/help dispatch
│   ├── daemon_process.go       # Service lifecycle, signals, startup handshake
│   ├── daemon_supervisor.go    # Supervisor loop, backoff restarts, graceful stop
│   ├── daemon_child.go         # RunChild panic/backoff loop
│   ├── daemon_state.go         # DaemonState, LoadDaemonState, Daemon.State
│   ├── pidfile.go              # Atomic PID records, cleanup, process signaling
│   ├── health.go               # HealthInterface, ReadyInterface, ServiceStatus
│   ├── worker_parent.go        # Background worker parent-process watch
│   ├── run_time.go             # Runtime helpers
│   └── *_test.go               # Unit, reliability, and integration tests
├── env/
│   ├── env.go                  # .env parser and typed accessors
│   ├── field.go                # Environment variable name constants
│   └── env_test.go
├── gui/
│   ├── table.go / row.go / column.go       # Table rendering
│   ├── border.go / border_chars.go         # Borders and width helpers
│   ├── wrap.go                             # Text wrapping helper
│   ├── term.go                             # Status lines and terminal width
│   └── *_test.go
├── util/
│   ├── util.go                 # Paths, file check, go-run detection, time units
│   └── util_test.go
├── examples/
│   ├── 01-basic/main.go        # Flags, subcommands, hierarchical flags
│   └── 02-daemon/main.go       # Daemon mode with start/reload/stop
├── .github/workflows/test.yml  # CI: go vet + go test with coverage
├── go.mod / go.sum
├── LICENSE
└── README.md
```

---

## Running the Examples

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
cat mydaemon.run.pid           # e.g. 12345-12346 (supervisor-worker)
cat mydaemon.run.pid.state.json
./mydaemon reload
./mydaemon stop
```

The daemon example builds a real binary because daemon mode cannot be launched through `go run`. Its `main` exits with a non-zero status when `Run` returns an error. The PID file is `<cwd>/mydaemon.run.pid` (app name `mydaemon`).

---

## Testing & CI

```bash
go test ./... -count=1
go vet ./...
go test -race ./... -count=1
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
```

The examples are separate Go modules (`examples/01-basic`, `examples/02-daemon`, each with a `replace` pointing at the repository root), so root-level `go test ./...` covers `app`, `env`, `gui`, and `util`. Statement coverage is currently about 87%; run the coverage command above for the current figure.

CI (`.github/workflows/test.yml`) runs on pushes and pull requests to `master`/`main` for Go `1.23` and `1.24`, executing:

```bash
go mod download
go vet ./app/ ./env/ ./gui/ ./util/
go test ./app/ ./env/ ./gui/ ./util/ -v -cover -coverprofile=coverage.out
go tool cover -func=coverage.out
```

---

## What's New in v1.4.0

- **Production-grade daemon supervision** — launcher/supervisor/worker process model, atomic `supervisor-worker` PID file, startup readiness handshake, exponential-backoff restarts, graceful process-group stop with timeouts, supervisor signal forwarding, and 1s `.env` reload.
- **Runtime observability** — optional `HealthInterface`/`ReadyInterface` callbacks, thread-safe `ServiceStatus`, atomic `DaemonState` state file with `LoadDaemonState`/`State`, and background worker parent-process watch.
- **Fixes and refactoring** — bug fixes and structural refactoring across `app`, `env`, `gui`, and `util`, with expanded unit and reliability test coverage.
- **Daemon example fixed** — `examples/02-daemon` now starts, reloads, and stops correctly end-to-end.
- **Documentation** — README rewritten for v1.4.0.

---

## License

Apache 2.0 — see [LICENSE](LICENSE)
