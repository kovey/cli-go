package app

import (
	"fmt"
	"strconv"
	"strings"
)

// GetString safely reads a string flag without panicking. Positional argument
// flags return their registered name, matching Flag.String semantics.
func GetString(reader FlagReader, names ...string) (string, error) {
	f, err := readTypedFlag(reader, TYPE_STRING, names...)
	if err != nil {
		return "", err
	}
	if f.isArg {
		return f.name, nil
	}
	if err := checkTypedFlag(f, TYPE_STRING); err != nil {
		return "", err
	}
	if !f.has {
		if f.def == nil {
			return "", missingDefaultError(f, "string")
		}
		value, ok := f.def.(string)
		if !ok {
			return "", invalidDefaultError(f, "string")
		}
		return value, nil
	}

	return f.value, nil
}

// GetInt safely reads an int flag without panicking.
func GetInt(reader FlagReader, names ...string) (int, error) {
	f, err := readTypedFlag(reader, TYPE_INT, names...)
	if err != nil {
		return 0, err
	}
	if f.isArg {
		return 0, argTypeError(f, "int")
	}
	if err := checkTypedFlag(f, TYPE_INT); err != nil {
		return 0, err
	}
	if !f.has {
		if f.def == nil {
			return 0, missingDefaultError(f, "int")
		}
		value, ok := f.def.(int)
		if !ok {
			return 0, invalidDefaultError(f, "int")
		}
		return value, nil
	}

	value, err := strconv.Atoi(f.value)
	if err != nil {
		return 0, fmt.Errorf("flag[%s] type[int] parse error: %w", f.name, err)
	}
	return value, nil
}

// GetBool safely reads a bool flag without panicking.
func GetBool(reader FlagReader, names ...string) (bool, error) {
	f, err := readTypedFlag(reader, TYPE_BOOL, names...)
	if err != nil {
		return false, err
	}
	if f.isArg {
		return false, argTypeError(f, "bool")
	}
	if err := checkTypedFlag(f, TYPE_BOOL); err != nil {
		return false, err
	}
	if !f.has {
		if f.def == nil {
			return false, missingDefaultError(f, "bool")
		}
		value, ok := f.def.(bool)
		if !ok {
			return false, invalidDefaultError(f, "bool")
		}
		return value, nil
	}

	value, err := strconv.ParseBool(f.value)
	if err != nil {
		return false, fmt.Errorf("flag[%s] type[bool] parse error: %w", f.name, err)
	}
	return value, nil
}

// GetFloat safely reads a float64 flag without panicking.
func GetFloat(reader FlagReader, names ...string) (float64, error) {
	f, err := readTypedFlag(reader, TYPE_FLOAT, names...)
	if err != nil {
		return 0, err
	}
	if f.isArg {
		return 0, argTypeError(f, "float")
	}
	if err := checkTypedFlag(f, TYPE_FLOAT); err != nil {
		return 0, err
	}
	if !f.has {
		if f.def == nil {
			return 0, missingDefaultError(f, "float")
		}
		value, ok := f.def.(float64)
		if !ok {
			return 0, invalidDefaultError(f, "float")
		}
		return value, nil
	}

	value, err := strconv.ParseFloat(f.value, 64)
	if err != nil {
		return 0, fmt.Errorf("flag[%s] type[float] parse error: %w", f.name, err)
	}
	return value, nil
}

func readTypedFlag(reader FlagReader, expected Type, names ...string) (*Flag, error) {
	path := strings.Join(names, "->")
	label := flagTypeName(expected)
	if reader == nil {
		return nil, fmt.Errorf("flag[%s] type[%s] reader is nil", path, label)
	}
	f, err := reader.Get(names...)
	if err != nil {
		return nil, fmt.Errorf("flag[%s] type[%s] read error: %w", path, label, err)
	}
	if f == nil {
		return nil, fmt.Errorf("flag[%s] type[%s] not found", path, label)
	}
	return f, nil
}

func checkTypedFlag(f *Flag, expected Type) error {
	label := flagTypeName(expected)
	if !f.hasValue {
		return fmt.Errorf("flag[%s] type[%s]: flag does not accept a value", f.name, label)
	}
	if f.t != expected {
		return fmt.Errorf("flag[%s] type[%s] mismatch: got %s", f.name, label, flagTypeName(f.t))
	}
	return nil
}

func argTypeError(f *Flag, expected string) error {
	return fmt.Errorf("flag[%s] type[%s] mismatch: positional arg is string", f.name, expected)
}

func missingDefaultError(f *Flag, expected string) error {
	return fmt.Errorf("flag[%s] type[%s] has no input value and no default", f.name, expected)
}

func invalidDefaultError(f *Flag, expected string) error {
	return fmt.Errorf("flag[%s] type[%s] default value type error", f.name, expected)
}

func flagTypeName(t Type) string {
	switch t {
	case TYPE_INT:
		return "int"
	case TYPE_STRING:
		return "string"
	case TYPE_BOOL:
		return "bool"
	case TYPE_FLOAT:
		return "float"
	default:
		return fmt.Sprintf("unknown(%d)", int(t))
	}
}
