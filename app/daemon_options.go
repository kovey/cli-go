package app

import "errors"

const (
	Ko_Cli_Daemon_Background    = "KO_CLI_DAEMON_BACKGROUND"
	Ko_Command_Start            = "start"
	Ko_Command_Reload           = "reload"
	Ko_Command_Stop             = "stop"
	Ko_Command_Kill             = "kill"
	Ko_Command_Restart          = "restart"
	Ko_Command_Daemon           = "daemon"
	ko_command_daemon_arg       = "--daemon"
	Ko_Command_Help             = "help"
	ko_command_help_arg         = "h"
	ko_command_version_arg      = "v"
	ko_command_version_long_arg = "version"
)

var (
	Err_App_Init                    = errors.New("app init failure")
	Err_App_Run                     = errors.New("app run failure")
	Err_Not_Restart                 = errors.New("app not restart")
	Err_App_Process_Exit_Unexpected = errors.New("app run process exit unexpected")
	Err_App_Unhealthy               = errors.New("app unhealthy: health check failed")
	Err_App_Parent_Exited           = errors.New("app parent exited")
	Err_App_CrashLoop               = errors.New("app worker crash loop")
	ErrAppCrashLoop                 = Err_App_CrashLoop
)
