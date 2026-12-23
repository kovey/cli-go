package gui

import (
	"strings"

	"github.com/kovey/debug-go/color"
)

type Row struct {
	columns []*Column
	index   int
}

func NewRow(index int) *Row {
	return &Row{index: index}
}

func (r *Row) AddColor(data string, c color.Color) {
	switch r.index {
	case 0:
		if len(r.columns) == 0 {
			r.columns = append(r.columns, NewColumnBy(data, Position_Left_Up, c))
			return
		}

		r.columns = append(r.columns, NewColumnBy(data, Position_Up, c))
	default:
		if len(r.columns) == 0 {
			r.columns = append(r.columns, NewColumnBy(data, Position_Left, c))
			return
		}

		r.columns = append(r.columns, NewColumnBy(data, Position_Center, c))
	}
}

func (r *Row) Add(data string) {
	r.AddColor(data, color.Color_None)
}

func (r *Row) Final(rowCount int) {
	length := len(r.columns)
	if length < 1 {
		return
	}

	if rowCount == 1 {
		r.finalSingleRow(length)
		return
	}

	if length == 1 {
		r.finalSingleColumn(rowCount)
		return
	}

	switch r.index {
	case 0:
		r.columns[length-1].Reset(Position_Right_Up)
	default:
		if rowCount-1 == r.index {
			r.columns[0].Reset(Position_Left_Down)
			for i := 1; i < length-1; i++ {
				r.columns[i].Reset(Position_Down)
			}
			r.columns[length-1].Reset(Position_Right_Down)
			return
		}

		r.columns[length-1].Reset(Position_Right)
	}
}

func (r *Row) finalSingleRow(length int) {
	first := r.columns[0]
	first.Add(Position_Left_Down)
	first.leftUp = Border_Left_Up

	if length == 1 {
		first.Add(Position_Right_Down)
		first.leftUp = Border_Left_Up
		first.leftDown = Border_Left_Bottom
		first.rightUp = Border_Right_Up
		first.rightDown = Border_Right_Bottom
		return
	}

	for i := 1; i < length-1; i++ {
		r.columns[i].Add(Position_Down)
		r.columns[i].leftUp = Border_T
	}

	last := r.columns[length-1]
	last.Add(Position_Right_Down)
	last.leftUp = Border_T
	last.rightUp = Border_Right_Up
}

func (r *Row) finalSingleColumn(rowCount int) {
	col := r.columns[0]
	switch {
	case r.index == 0:
		col.Reset(Position_Right_Up)
		col.leftUp = Border_Left_Up
	case rowCount-1 == r.index:
		col.Reset(Position_Right_Down)
		col.leftUp = Border_Left_Center
		col.leftDown = Border_Left_Bottom
	default:
		col.Reset(Position_Right)
		col.leftUp = Border_Left_Center
	}
}

func (t *Row) ColumnLen(index int) int {
	if index < 0 || index >= len(t.columns) {
		return 0
	}

	return t.columns[index].Len
}

func (t *Row) UpBorder() string {
	var borders = make([]string, len(t.columns))
	for i, column := range t.columns {
		borders[i] = column.UpBorder()
	}

	return strings.Join(borders, "")
}

func (t *Row) DownBorder() string {
	var borders = make([]string, len(t.columns))
	for i, column := range t.columns {
		borders[i] = column.DownBorder()
	}

	return strings.Join(borders, "")
}

func (t *Row) Text() string {
	var texts = make([]string, len(t.columns))
	for i, column := range t.columns {
		texts[i] = column.Text()
	}

	return strings.Join(texts, "")
}

func (t *Row) Adjust(index, maxLen int) {
	if index < 0 || index >= len(t.columns) {
		return
	}

	t.columns[index].Adjust(maxLen)
}
