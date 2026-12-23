// Package app provides the CLI application lifecycle: flag parsing, help and
// version output, and daemon mode with a supervising process, atomic pid
// files, signal handling, and supervised restarts. It also offers optional
// health/readiness callbacks (HealthInterface, ReadyInterface), a thread-safe
// ServiceStatus snapshot, a parent-process watcher for background workers, and
// an atomic daemon state file readable through LoadDaemonState and Daemon.State.
package app
