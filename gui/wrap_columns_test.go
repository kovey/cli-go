package gui

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWrapColumnsAndLines(t *testing.T) {
	w := NewWrap("abcdefghij", 3, Position_Left_Up)
	columns := w.Columns()
	if len(columns) != 4 {
		t.Fatalf("columns = %d, want 4", len(columns))
	}
	if got := strings.Join(w.Lines(), ""); got != "abcdefghij" {
		t.Fatalf("joined lines = %q, want abcdefghij", got)
	}
	if got := strings.Join(w.Lines(), "|"); got != "abc|def|ghi|j" {
		t.Fatalf("lines = %q, want abc|def|ghi|j", got)
	}

	// Repeated calls must be stable and must not accumulate columns.
	for i := 0; i < 3; i++ {
		again := w.Columns()
		if len(again) != 4 {
			t.Fatalf("call %d columns = %d, want 4", i, len(again))
		}
		if got := strings.Join(w.Lines(), ""); got != "abcdefghij" {
			t.Fatalf("call %d joined lines = %q", i, got)
		}
	}
}

func TestWrapColumnsMultibyte(t *testing.T) {
	w := NewWrap("中文测试", 2, Position_Left_Up)
	lines := w.Lines()
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	for i, line := range lines {
		if !utf8.ValidString(line) {
			t.Fatalf("line %d is not valid UTF-8: %q", i, line)
		}
	}
	if got := strings.Join(lines, ""); got != "中文测试" {
		t.Fatalf("joined = %q, want 中文测试", got)
	}
}

func TestWrapColumnsNonPositiveWeight(t *testing.T) {
	for _, weight := range []int{0, -1, -10} {
		w := NewWrap("abcdef", weight, Position_Up)
		lines := w.Lines()
		if len(lines) == 0 {
			t.Fatalf("weight %d produced no lines", weight)
		}
		if got := strings.Join(lines, ""); got != "abcdef" {
			t.Fatalf("weight %d joined = %q, want abcdef", weight, got)
		}
		if got := strings.Join(w.Lines(), ""); got != "abcdef" {
			t.Fatalf("weight %d repeated call joined = %q", weight, got)
		}
	}
}

func TestWrapColumnsShortAndEmptyText(t *testing.T) {
	short := NewWrap("short", 10, Position_Left_Up)
	if lines := short.Lines(); len(lines) != 1 || lines[0] != "short" {
		t.Fatalf("short lines = %q, want [short]", lines)
	}

	empty := NewWrap("", 3, Position_Left_Up)
	lines := empty.Lines()
	if len(lines) != 1 || lines[0] != "" {
		t.Fatalf("empty lines = %q, want [\"\"]", lines)
	}
}
