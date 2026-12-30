package app

import (
	"fmt"
	"strconv"
)

type Type int

const (
	TypeInt    Type = 1
	TypeString Type = 2
	TypeBool   Type = 3
	TypeFloat  Type = 4
)

type Flag struct {
	name     string
	t        Type
	def      any
	comment  string
	value    string
	has      bool
	hasValue bool
	isShort  bool
	index    int
	isArg    bool
	children *Flags
}

func (f *Flag) AddChild(flag *Flag) {
	if f.children == nil {
		f.children = NewFlags()
	}

	f.children.Add(flag)
}

func (f *Flag) IsInput() bool {
	return f.has
}

func (f *Flag) checkDefault() {
	if f.has {
		return
	}

	if f.def == nil {
		return
	}

	switch f.t {
	case TypeBool:
		if _, ok := f.def.(bool); !ok {
			panic(fmt.Sprintf("%s default value not bool", f.name))
		}
	case TypeInt:
		if _, ok := f.def.(int); !ok {
			panic(fmt.Sprintf("%s default value not int", f.name))
		}
	case TypeFloat:
		if _, ok := f.def.(float64); !ok {
			panic(fmt.Sprintf("%s default value not float64", f.name))
		}
	case TypeString:
		if _, ok := f.def.(string); !ok {
			panic(fmt.Sprintf("%s default value not string", f.name))
		}
	}
}

func (f *Flag) _value(typ Type) any {
	if !f.hasValue {
		panic(fmt.Sprintf("%s has not value", f.name))
	}

	if f.t != typ {
		panic(fmt.Sprintf("%s type error", f.name))
	}

	if !f.has {
		if f.def == nil {
			panic(fmt.Sprintf("%s not input value", f.name))
		}

		return f.def
	}

	switch f.t {
	case TypeBool:
		tmp, err := strconv.ParseBool(f.value)
		if err != nil {
			panic(err)
		}

		return tmp
	case TypeFloat:
		tmp, err := strconv.ParseFloat(f.value, 64)
		if err != nil {
			panic(err)
		}

		return tmp
	case TypeInt:
		tmp, err := strconv.Atoi(f.value)
		if err != nil {
			panic(err)
		}

		return tmp
	default:
		return f.value
	}
}

func (f *Flag) String() string {
	if f.isArg {
		return f.name
	}

	return f._value(TypeString).(string)
}

func (f *Flag) Int() int {
	return f._value(TypeInt).(int)
}

func (f *Flag) Bool() bool {
	return f._value(TypeBool).(bool)
}

func (f *Flag) Float() float64 {
	return f._value(TypeFloat).(float64)
}
