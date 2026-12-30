package app

import (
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
