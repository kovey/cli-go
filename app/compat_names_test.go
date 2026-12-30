package app

import (
	"errors"
	"reflect"
	"testing"
)

var (
	_ FlagRegistrar      = (*App)(nil)
	_ FlagReader         = (*App)(nil)
	_ ContextProvider    = (*App)(nil)
	_ ChildRunner        = (*App)(nil)
	_ CommandLineCleaner = (*App)(nil)
	_ AppInterface       = (*App)(nil)
	_ AppInterface       = (*Daemon)(nil)
)

func TestCompatAliasValues(t *testing.T) {
	if TypeString != TYPE_STRING || TypeInt != TYPE_INT || TypeBool != TYPE_BOOL || TypeFloat != TYPE_FLOAT {
		t.Fatal("type aliases do not match legacy constants")
	}
	if CommandStart != Ko_Command_Start || CommandReload != Ko_Command_Reload ||
		CommandStop != Ko_Command_Stop || CommandKill != Ko_Command_Kill ||
		CommandRestart != Ko_Command_Restart || CommandDaemon != Ko_Command_Daemon ||
		CommandHelp != Ko_Command_Help {
		t.Fatal("command aliases do not match legacy constants")
	}

	aliases := []struct {
		alias any
		old   error
	}{
		{ErrAppInit, Err_App_Init},
		{ErrAppRun, Err_App_Run},
		{ErrNotRestart, Err_Not_Restart},
		{ErrAppProcessExitUnexpected, Err_App_Process_Exit_Unexpected},
		{ErrAppUnhealthy, Err_App_Unhealthy},
		{ErrAppParentExited, Err_App_Parent_Exited},
		{ErrAppCrashLoop, Err_App_CrashLoop},
	}
	for _, item := range aliases {
		if item.alias != item.old {
			t.Fatalf("error alias %v != legacy %v", item.alias, item.old)
		}
		if !errors.Is(item.old, item.alias.(error)) {
			t.Fatalf("errors.Is failed for %v", item.alias)
		}
	}
}

func TestAppInterfaceComposition(t *testing.T) {
	iface := reflect.TypeOf((*AppInterface)(nil)).Elem()
	parts := []reflect.Type{
		reflect.TypeOf((*FlagRegistrar)(nil)).Elem(),
		reflect.TypeOf((*FlagReader)(nil)).Elem(),
		reflect.TypeOf((*ContextProvider)(nil)).Elem(),
		reflect.TypeOf((*ChildRunner)(nil)).Elem(),
		reflect.TypeOf((*CommandLineCleaner)(nil)).Elem(),
	}
	for _, part := range parts {
		if !iface.Implements(part) {
			t.Fatalf("AppInterface does not embed %s", part)
		}
	}

	var a AppInterface = New("iface-compose-test")
	if a.Name() != "iface-compose-test" {
		t.Fatalf("Name = %q", a.Name())
	}
	var _ FlagRegistrar = a
	var _ FlagReader = a
	var _ ContextProvider = a
	var _ ChildRunner = a
	var _ CommandLineCleaner = a
}
