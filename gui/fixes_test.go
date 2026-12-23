package gui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kovey/debug-go/color"
)

func TestTableSingleRowBorders(t *testing.T) {
	table := NewTable()
	table.Add(0, "ID")
	table.Add(0, "Name")
	table.adjust()

	row := table.rows[0]
	if got := row.UpBorder(); got != "┌──┬────┐" {
		t.Errorf("UpBorder = %q, want %q", got, "┌──┬────┐")
	}
	if got := row.Text(); got != "│ID│Name│" {
		t.Errorf("Text = %q, want %q", got, "│ID│Name│")
	}
	if got := row.DownBorder(); got != "└──┴────┘" {
		t.Errorf("DownBorder = %q, want %q", got, "└──┴────┘")
	}
}

func TestTableSingleCellBorders(t *testing.T) {
	table := NewTable()
	table.Add(0, "only")
	table.adjust()

	row := table.rows[0]
	if got := row.UpBorder(); got != "┌────┐" {
		t.Errorf("UpBorder = %q, want %q", got, "┌────┐")
	}
	if got := row.Text(); got != "│only│" {
		t.Errorf("Text = %q, want %q", got, "│only│")
	}
	if got := row.DownBorder(); got != "└────┘" {
		t.Errorf("DownBorder = %q, want %q", got, "└────┘")
	}
}

func TestTableSingleColumnBorders(t *testing.T) {
	table := NewTable()
	table.Add(0, "first")
	table.Add(1, "second")
	table.adjust()

	first := table.rows[0]
	if got := first.UpBorder(); got != "┌──────┐" {
		t.Errorf("first UpBorder = %q, want %q", got, "┌──────┐")
	}
	if got := first.Text(); got != "│ first│" {
		t.Errorf("first Text = %q, want %q", got, "│ first│")
	}

	second := table.rows[1]
	if got := second.UpBorder(); got != "├──────┤" {
		t.Errorf("second UpBorder = %q, want %q", got, "├──────┤")
	}
	if got := second.Text(); got != "│second│" {
		t.Errorf("second Text = %q, want %q", got, "│second│")
	}
	if got := second.DownBorder(); got != "└──────┘" {
		t.Errorf("second DownBorder = %q, want %q", got, "└──────┘")
	}
}

func TestTableReadjustAfterShow(t *testing.T) {
	table := NewTable()
	table.Add(0, "a")
	table.adjust()
	before := table.rows[0].Text()
	if before != "│a│" {
		t.Fatalf("initial Text = %q, want %q", before, "│a│")
	}

	table.Add(1, "longer")
	table.adjust()

	if got := table.rows[0].Text(); got != "│ a    │" {
		t.Errorf("first row Text after re-adjust = %q, want %q", got, "│ a    │")
	}
	if got := table.rows[1].Text(); got != "│longer│" {
		t.Errorf("second row Text = %q, want %q", got, "│longer│")
	}
}

func TestTableMixedColumnCounts(t *testing.T) {
	table := NewTable()
	table.Add(0, "a")
	table.Add(1, "b")
	table.Add(1, "long")
	table.Add(1, "c")
	table.adjust()

	if len(table.rows[1].columns) != 3 {
		t.Fatalf("row1 columns = %d, want 3", len(table.rows[1].columns))
	}
	if got := table.rows[1].Text(); got != "│b│long│c│" {
		t.Errorf("row1 Text = %q, want %q", got, "│b│long│c│")
	}
	if got := table.rows[0].Text(); got != "│a│" {
		t.Errorf("row0 Text = %q, want %q", got, "│a│")
	}
}

func TestTableAddColorNegativeIndex(t *testing.T) {
	table := NewTable()
	table.AddColor(-1, "x", color.Color_None)
	if len(table.rows) != 0 {
		t.Errorf("rows = %d, want 0", len(table.rows))
	}
}

func TestTableAddColorAtIndexLen(t *testing.T) {
	table := NewTable()
	table.AddColor(0, "header", color.Color_Blue)
	if len(table.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(table.rows))
	}
	if len(table.rows[0].columns) != 1 || table.rows[0].columns[0].Data != "header" {
		t.Errorf("unexpected first cell state: %+v", table.rows[0].columns)
	}
}

func TestColumnAdjustIdempotent(t *testing.T) {
	c := NewColumn("a", Position_Left_Up)
	maxLen := c.Len + 4
	c.Adjust(maxLen)
	first := c.Text()
	c.Adjust(maxLen)
	if c.Text() != first {
		t.Errorf("repeated Adjust changed Text: first=%q second=%q", first, c.Text())
	}
}

func TestBorderAdjustIdempotent(t *testing.T) {
	b := NewBorder(Border_Horizontal)
	maxLen := b.Len + 4
	b.Adjust(maxLen)
	first := b.Text()
	b.Adjust(maxLen)
	if b.Text() != first {
		t.Errorf("repeated Adjust changed Text: first=%q second=%q", first, b.Text())
	}
}

func TestWrapMultibyte(t *testing.T) {
	w := NewWrap("中文测试", 2, Position_Left_Up)
	w.init()

	if len(w.columns) != 2 {
		t.Fatalf("columns = %d, want 2", len(w.columns))
	}
	var joined strings.Builder
	for i, col := range w.columns {
		if !utf8.ValidString(col.Data) {
			t.Fatalf("column %d is not valid UTF-8: %q", i, col.Data)
		}
		if len([]rune(col.Data)) != 2 {
			t.Errorf("column %d rune len = %d, want 2", i, len([]rune(col.Data)))
		}
		joined.WriteString(col.Data)
	}
	if joined.String() != "中文测试" {
		t.Errorf("joined = %q, want 中文测试", joined.String())
	}
}

func TestWrapNonPositiveWeight(t *testing.T) {
	w := NewWrap("abcdef", -1, Position_Left_Up)
	w.init()

	var joined strings.Builder
	for _, col := range w.columns {
		joined.WriteString(col.Data)
	}
	if joined.String() != "abcdef" {
		t.Errorf("joined = %q, want abcdef", joined.String())
	}
	if len(w.columns) == 0 {
		t.Error("expected columns after init")
	}
}

func TestIsChineseExcludesPipe(t *testing.T) {
	if IsChinese("|") {
		t.Error("pipe character should not be treated as Chinese punctuation")
	}
}

func TestMiddleWidth(t *testing.T) {
	got := middleWidth("中", "ab", 10)
	if len(got) != 6 {
		t.Errorf("middleWidth length = %d, want 6 (display width %d)", len(got), displayWidth(got))
	}
	if !strings.HasPrefix(got, " ") {
		t.Errorf("middleWidth = %q, want leading space", got)
	}

	if got := middleWidth("abcdef", "gh", 5); got != " " {
		t.Errorf("middleWidth overflow = %q, want single space", got)
	}
}
