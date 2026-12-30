package app

import "errors"

const (
	DaemonBackgroundEnv         = "KO_CLI_DAEMON_BACKGROUND"
	CommandStart                = "start"
	CommandReload               = "reload"
	CommandStop                 = "stop"
	CommandKill                 = "kill"
	CommandRestart              = "restart"
	CommandDaemon               = "daemon"
	ko_command_daemon_arg       = "--daemon"
	CommandHelp                 = "help"
	ko_command_help_arg         = "h"
	ko_command_version_arg      = "v"
	ko_command_version_long_arg = "version"
)

var (
	ErrAppInit                  = errors.New("app init failure")
	ErrAppRun                   = errors.New("app run failure")
	ErrNotRestart               = errors.New("app not restart")
	ErrAppProcessExitUnexpected = errors.New("app run process exit unexpected")
	ErrAppUnhealthy             = errors.New("app unhealthy: health check failed")
	ErrAppParentExited          = errors.New("app parent exited")
	ErrAppCrashLoop             = errors.New("app worker crash loop")
)
