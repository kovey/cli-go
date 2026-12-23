package gui

import (
	"strings"

	"github.com/kovey/debug-go/color"
)

type Column struct {
	Data      string
	Len       int
	prev      string
	suff      string
	leftUp    string
	left      string
	leftDown  string
	up        *Border
	down      *Border
	rightUp   string
	right     string
	rightDown string
	p         Position
	color     color.Color
}

type positionBorders struct {
	leftUp    string
	leftDown  string
	up        bool
	down      bool
	rightUp   string
	rightDown string
	left      string
	right     string
}

var positionBordersMap = map[Position]positionBorders{
	Position_Center: {
		leftUp: Border_Center,
		up:     true,
		left:   Border_Vertical,
	},
	Position_Down: {
		leftUp:   Border_Center,
		leftDown: Border_Un_T,
		up:       true,
		down:     true,
		left:     Border_Vertical,
	},
	Position_Left: {
		leftUp: Border_Left_Center,
		up:     true,
		left:   Border_Vertical,
	},
	Position_Left_Down: {
		leftUp:   Border_Left_Center,
		leftDown: Border_Left_Bottom,
		up:       true,
		down:     true,
		left:     Border_Vertical,
	},
	Position_Left_Up: {
		leftUp: Border_Left_Up,
		up:     true,
		left:   Border_Vertical,
	},
	Position_Right: {
		leftUp:  Border_Center,
		up:      true,
		rightUp: Border_Right_Center,
		left:    Border_Vertical,
		right:   Border_Vertical,
	},
	Position_Right_Down: {
		leftUp:    Border_Center,
		leftDown:  Border_Un_T,
		up:        true,
		down:      true,
		rightUp:   Border_Right_Center,
		rightDown: Border_Right_Bottom,
		left:      Border_Vertical,
		right:     Border_Vertical,
	},
	Position_Right_Up: {
		leftUp:  Border_T,
		up:      true,
		rightUp: Border_Right_Up,
		left:    Border_Vertical,
		right:   Border_Vertical,
	},
	Position_Up: {
		leftUp: Border_T,
		up:     true,
		left:   Border_Vertical,
	},
}

func NewColumn(data string, p Position) *Column {
	r := &Column{Data: data, p: p}
	r.init()
	return r
}

func NewColumnBy(data string, p Position, c color.Color) *Column {
	r := &Column{Data: data, p: p, color: c}
	r.init()
	return r
}

func (r *Column) Add(p Position) {
	r.p = p
	r.prev = ""
	r.suff = ""
	r.init()
}

func (r *Column) Reset(p Position) {
	r.Add(p)
}

func (r *Column) init() {
	if spec, ok := positionBordersMap[r.p]; ok {
		r.leftUp = spec.leftUp
		r.leftDown = spec.leftDown
		r.rightUp = spec.rightUp
		r.rightDown = spec.rightDown
		r.left = spec.left
		r.right = spec.right
		r.up = nil
		r.down = nil
		if spec.up {
			r.up = NewBorder(Border_Horizontal)
		}
		if spec.down {
			r.down = NewBorder(Border_Horizontal)
		}
	}

	r.Len = len(Border_Left_Up) + len(Border_Right_Up) + displayWidth(r.Data)
}

func (r *Column) Adjust(maxLen int) {
	if r.up != nil {
		r.up.Adjust(maxLen)
	}
	if r.down != nil {
		r.down.Adjust(maxLen)
	}

	r.prev = ""
	r.suff = ""
	if maxLen <= r.Len {
		return
	}

	sub := maxLen - r.Len
	r.prev = " "
	if sub > 1 {
		r.suff = strings.Repeat(" ", sub-1)
	}
}

func (r *Column) UpBorder() string {
	return r.leftUp + r.up.Text() + r.rightUp
}

func (r *Column) DownBorder() string {
	return r.leftDown + r.down.Text() + r.rightDown
}

func (r *Column) Text() string {
	data := r.Data
	switch r.color {
	case color.Color_Blue:
		data = color.Blue(data)
	case color.Color_Cyan:
		data = color.Cyan(data)
	case color.Color_Green:
		data = color.Green(data)
	case color.Color_Magenta:
		data = color.Magenta(data)
	case color.Color_Red:
		data = color.Red(data)
	case color.Color_White:
		data = color.White(data)
	case color.Color_Yellow:
		data = color.Yellow(data)
	}

	return r.left + r.prev + data + r.suff + r.right
}
