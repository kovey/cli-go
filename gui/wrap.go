package gui

type Wrap struct {
	columns []*Column
	Weight  int
	pos     Position
	data    string
}

func NewWrap(data string, weight int, pos Position) *Wrap {
	return &Wrap{data: data, Weight: weight, pos: pos}
}

// Columns returns the wrapped columns. It builds the layout on first use and
// rebuilds it on every call without accumulating duplicate columns.
func (w *Wrap) Columns() []*Column {
	w.init()
	return w.columns
}

// Lines returns the data of each wrapped column in order.
func (w *Wrap) Lines() []string {
	columns := w.Columns()
	lines := make([]string, len(columns))
	for i, column := range columns {
		lines[i] = column.Data
	}

	return lines
}

func (w *Wrap) init() {
	w.columns = nil
	if w.Weight <= 0 {
		w.Weight = 1
	}

	texts := []rune(w.data)
	textLen := len(texts)
	if textLen <= w.Weight {
		w.columns = append(w.columns, NewColumn(w.data, w.pos))
		return
	}

	count := (textLen + w.Weight - 1) / w.Weight
	for i := 0; i < count; i++ {
		start := i * w.Weight
		end := start + w.Weight
		if end > textLen {
			end = textLen
		}

		w.columns = append(w.columns, NewColumn(string(texts[start:end]), w.columnPosition(i, count)))
	}
}

func (w *Wrap) columnPosition(index, count int) Position {
	switch w.pos {
	case Position_Left_Up, Position_Right_Up:
		if index == 0 {
			return w.pos
		}
		return Position_Left
	case Position_Up:
		if index == 0 {
			return Position_Up
		}
		return Position_Center
	case Position_Left_Down, Position_Right_Down:
		if index == count-1 {
			return w.pos
		}
		return Position_Left
	case Position_Down:
		if index == count-1 {
			return Position_Down
		}
		return Position_Center
	default:
		return w.pos
	}
}
