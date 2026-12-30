package app

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type stubReader struct {
	flag *Flag
	err  error
}

func (r stubReader) Get(names ...string) (*Flag, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.flag, nil
}

func (r stubReader) Arg(index int, t Type) (*Flag, error) {
	if r.err != nil {
		return nil, r.err
	}
	return nil, errors.New("arg not found")
}

func parseTypedApp(t *testing.T, register func(*App), args ...string) *App {
	t.Helper()
	a := New("typed-reader-test", WithOutput(io.Discard), WithLogger(&captureLogger{}))
	if register != nil {
		register(a)
	}
	if err := a.getCmdLine().ParseE(args); err != nil {
		t.Fatalf("ParseE(%v) error: %v", args, err)
	}
	return a
}

func registerTypedFlags(a *App) {
	a.FlagLong("name", "def-name", TypeString, "name")
	a.FlagLong("port", 8080, TypeInt, "port")
	a.FlagLong("ratio", 1.5, TypeFloat, "ratio")
	a.FlagLong("debug", false, TypeBool, "debug")
}

func TestTypedFlagGettersParseInput(t *testing.T) {
	a := parseTypedApp(t, registerTypedFlags,
		"--name=alice", "--port=9090", "--ratio=2.25", "--debug=true")

	if got, err := GetString(a, "name"); err != nil || got != "alice" {
		t.Fatalf("GetString = %q, %v; want alice, nil", got, err)
	}
	if got, err := GetInt(a, "port"); err != nil || got != 9090 {
		t.Fatalf("GetInt = %d, %v; want 9090, nil", got, err)
	}
	if got, err := GetFloat(a, "ratio"); err != nil || got != 2.25 {
		t.Fatalf("GetFloat = %v, %v; want 2.25, nil", got, err)
	}
	if got, err := GetBool(a, "debug"); err != nil || !got {
		t.Fatalf("GetBool = %v, %v; want true, nil", got, err)
	}
}

func TestTypedFlagGettersReturnDefaults(t *testing.T) {
	a := parseTypedApp(t, registerTypedFlags)

	if got, err := GetString(a, "name"); err != nil || got != "def-name" {
		t.Fatalf("GetString default = %q, %v", got, err)
	}
	if got, err := GetInt(a, "port"); err != nil || got != 8080 {
		t.Fatalf("GetInt default = %d, %v", got, err)
	}
	if got, err := GetFloat(a, "ratio"); err != nil || got != 1.5 {
		t.Fatalf("GetFloat default = %v, %v", got, err)
	}
	if got, err := GetBool(a, "debug"); err != nil || got {
		t.Fatalf("GetBool default = %v, %v", got, err)
	}
}

func TestTypedFlagGettersMissingAndNilReader(t *testing.T) {
	a := parseTypedApp(t, registerTypedFlags)

	if _, err := GetString(a, "missing"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("GetString missing error = %v, want error naming flag", err)
	}
	if _, err := GetInt(nil, "port"); err == nil || !strings.Contains(err.Error(), "port") {
		t.Fatalf("GetInt nil reader error = %v, want error naming flag", err)
	}
	if _, err := GetBool(a, "missing"); err == nil {
		t.Fatal("GetBool missing should error")
	}
	if _, err := GetFloat(a, "missing"); err == nil {
		t.Fatal("GetFloat missing should error")
	}

	stubErr := errors.New("lookup failure")
	if _, err := GetInt(stubReader{err: stubErr}, "port"); !errors.Is(err, stubErr) {
		t.Fatalf("GetInt reader error = %v, want wrapped %v", err, stubErr)
	}
	if _, err := GetString(stubReader{}, "name"); err == nil {
		t.Fatal("GetString nil flag without error should return error")
	}
}

func TestTypedFlagGettersTypeMismatch(t *testing.T) {
	a := parseTypedApp(t, registerTypedFlags)

	cases := []struct {
		name string
		call func() error
		want []string
	}{
		{"string-as-int", func() error { _, err := GetInt(a, "name"); return err }, []string{"name", "int"}},
		{"int-as-string", func() error { _, err := GetString(a, "port"); return err }, []string{"port", "string"}},
		{"bool-as-int", func() error { _, err := GetInt(a, "debug"); return err }, []string{"debug", "int"}},
		{"float-as-bool", func() error { _, err := GetBool(a, "ratio"); return err }, []string{"ratio", "bool"}},
		{"string-as-float", func() error { _, err := GetFloat(a, "name"); return err }, []string{"name", "float"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatal("expected type mismatch error")
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("error %q should mention %q", err.Error(), part)
				}
			}
		})
	}
}

func TestTypedFlagGettersNonValueFlag(t *testing.T) {
	a := parseTypedApp(t, func(a *App) {
		a.FlagNonValueLong("verbose", "verbose output")
	}, "--verbose")

	if _, err := GetString(a, "verbose"); err == nil || !strings.Contains(err.Error(), "verbose") {
		t.Fatalf("GetString non-value error = %v", err)
	}
	if _, err := GetBool(a, "verbose"); err == nil {
		t.Fatal("GetBool non-value should error")
	}
	if _, err := GetInt(a, "verbose"); err == nil {
		t.Fatal("GetInt non-value should error")
	}
	if _, err := GetFloat(a, "verbose"); err == nil {
		t.Fatal("GetFloat non-value should error")
	}
}

func TestTypedFlagGettersNilDefaultNotInput(t *testing.T) {
	a := parseTypedApp(t, func(a *App) {
		a.FlagLong("nil-str", nil, TypeString, "nil string")
		a.FlagLong("nil-int", nil, TypeInt, "nil int")
		a.FlagLong("nil-bool", nil, TypeBool, "nil bool")
		a.FlagLong("nil-float", nil, TypeFloat, "nil float")
	})

	if _, err := GetString(a, "nil-str"); err == nil {
		t.Fatal("GetString nil default should error")
	}
	if _, err := GetInt(a, "nil-int"); err == nil {
		t.Fatal("GetInt nil default should error")
	}
	if _, err := GetBool(a, "nil-bool"); err == nil {
		t.Fatal("GetBool nil default should error")
	}
	if _, err := GetFloat(a, "nil-float"); err == nil {
		t.Fatal("GetFloat nil default should error")
	}
}

func TestTypedFlagGettersInvalidValues(t *testing.T) {
	a := parseTypedApp(t, registerTypedFlags,
		"--port=not-a-number", "--ratio=not-a-float", "--debug=not-a-bool")

	if _, err := GetInt(a, "port"); err == nil || !strings.Contains(err.Error(), "port") {
		t.Fatalf("GetInt invalid value error = %v", err)
	}
	if _, err := GetFloat(a, "ratio"); err == nil || !strings.Contains(err.Error(), "ratio") {
		t.Fatalf("GetFloat invalid value error = %v", err)
	}
	if _, err := GetBool(a, "debug"); err == nil || !strings.Contains(err.Error(), "debug") {
		t.Fatalf("GetBool invalid value error = %v", err)
	}
}

func TestTypedFlagGettersPositionalArg(t *testing.T) {
	a := parseTypedApp(t, func(a *App) {
		a.FlagArg("start", "start app")
	}, "start")

	if got, err := GetString(a, "start"); err != nil || got != "start" {
		t.Fatalf("GetString arg = %q, %v; want start, nil", got, err)
	}
	if _, err := GetInt(a, "start"); err == nil || !strings.Contains(err.Error(), "start") {
		t.Fatalf("GetInt arg error = %v", err)
	}
	if _, err := GetBool(a, "start"); err == nil {
		t.Fatal("GetBool arg should error")
	}
	if _, err := GetFloat(a, "start"); err == nil {
		t.Fatal("GetFloat arg should error")
	}
}

func TestTypedFlagGettersInvalidStoredDefaultsAndUnknownType(t *testing.T) {
	badDefaults := []struct {
		flag *Flag
		call func(FlagReader) error
	}{
		{&Flag{name: "bad-str", t: TYPE_STRING, def: 42}, func(r FlagReader) error { _, err := GetString(r, "bad-str"); return err }},
		{&Flag{name: "bad-int", t: TYPE_INT, def: "x"}, func(r FlagReader) error { _, err := GetInt(r, "bad-int"); return err }},
		{&Flag{name: "bad-bool", t: TYPE_BOOL, def: "x"}, func(r FlagReader) error { _, err := GetBool(r, "bad-bool"); return err }},
		{&Flag{name: "bad-float", t: TYPE_FLOAT, def: "x"}, func(r FlagReader) error { _, err := GetFloat(r, "bad-float"); return err }},
	}
	for _, tc := range badDefaults {
		f := tc.flag
		f.hasValue = true
		if err := tc.call(stubReader{flag: f}); err == nil {
			t.Fatalf("%s invalid default should error", f.name)
		}
	}
	if got := flagTypeName(Type(99)); !strings.Contains(got, "unknown") {
		t.Fatalf("flagTypeName unknown = %q", got)
	}
}
