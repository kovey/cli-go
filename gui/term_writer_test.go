package gui

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriterPrintlnFunctions(t *testing.T) {
	buf := &bytes.Buffer{}
	PrintlnTo(buf, "left", " | ", "right")
	out := buf.String()
	for _, want := range []string{"left", " | ", "right"} {
		if !strings.Contains(out, want) {
			t.Fatalf("PrintlnTo output missing %q: %q", want, out)
		}
	}

	buf.Reset()
	PrintlnNormalTo(buf, "process", "done")
	if !strings.Contains(buf.String(), "process") || !strings.Contains(buf.String(), "done") {
		t.Fatalf("PrintlnNormalTo output wrong: %q", buf.String())
	}

	buf.Reset()
	PrintlnOkTo(buf, "task %s completed", "build")
	if !strings.Contains(buf.String(), "task build completed") || !strings.Contains(buf.String(), "ok") {
		t.Fatalf("PrintlnOkTo output wrong: %q", buf.String())
	}

	buf.Reset()
	PrintlnFailureTo(buf, "task %s failed", "build")
	if !strings.Contains(buf.String(), "task build failed") || !strings.Contains(buf.String(), "failure") {
		t.Fatalf("PrintlnFailureTo output wrong: %q", buf.String())
	}
}

func TestWriterPrintlnBackground(t *testing.T) {
	old := isBackground
	isBackground = true
	t.Cleanup(func() { isBackground = old })

	buf := &bytes.Buffer{}
	PrintlnTo(buf, "a", "b", "c")
	if !strings.HasPrefix(buf.String(), "\r\n") {
		t.Fatalf("background PrintlnTo should start with CRLF: %q", buf.String())
	}
}

func TestTableShowToWriter(t *testing.T) {
	buf := &bytes.Buffer{}
	tb := NewTable()
	tb.Add(0, "App Name")
	tb.Add(1, "demo")
	tb.ShowTo(buf)
	if !strings.Contains(buf.String(), "App Name") || !strings.Contains(buf.String(), "demo") {
		t.Fatalf("Table.ShowTo output wrong: %q", buf.String())
	}
}
