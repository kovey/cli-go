// Package app provides an embedded single-machine Go CLI framework for
// Unix-like systems: hierarchical subcommands and typed flags, help and version
// output, and daemon mode with a supervising process, atomic 4-segment pid
// files with session-id identity checks, a supervisor/worker control channel with
// heartbeat watchdogs, configurable restart policies, and an atomic schema v2
// state file readable through LoadDaemonState and Daemon.State.
//
// Each application instance owns its command line, configuration (Config,
// DefaultConfig, Option) and lifecycle context, so multiple instances can run
// in one process without sharing global command-line state. CommandLine.Parse
// and Run/RunContext return errors instead of terminating the process; callers
// decide exit codes. Optional HealthInterface/ReadyInterface callbacks and a
// thread-safe ServiceStatus snapshot expose readiness and liveness, while
// Logger, Output and Clock can be injected for custom logging, output
// destinations and deterministic testing.
package app
