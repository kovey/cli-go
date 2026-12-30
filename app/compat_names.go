package app

// Idiomatic aliases for flag types and builtin commands.
const (
	TypeString = TYPE_STRING
	TypeInt    = TYPE_INT
	TypeBool   = TYPE_BOOL
	TypeFloat  = TYPE_FLOAT

	CommandStart   = Ko_Command_Start
	CommandReload  = Ko_Command_Reload
	CommandStop    = Ko_Command_Stop
	CommandKill    = Ko_Command_Kill
	CommandRestart = Ko_Command_Restart
	CommandDaemon  = Ko_Command_Daemon
	CommandHelp    = Ko_Command_Help
)

// Idiomatic aliases for app errors. ErrAppCrashLoop already exists in
// daemon_options.go and is intentionally not redefined here.
var (
	ErrAppInit                  = Err_App_Init
	ErrAppRun                   = Err_App_Run
	ErrNotRestart               = Err_Not_Restart
	ErrAppProcessExitUnexpected = Err_App_Process_Exit_Unexpected
	ErrAppUnhealthy             = Err_App_Unhealthy
	ErrAppParentExited          = Err_App_Parent_Exited
)
