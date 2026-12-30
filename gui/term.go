package gui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kovey/debug-go/color"
	"golang.org/x/term"
)

var isBackground = false

func Background() {
	isBackground = true
}

func Middle(left, right string) string {
	w, _, err := term.GetSize(int(os.Stdin.Fd()))
	if err != nil {
		return " "
	}

	return middleWidth(left, right, w)
}

func middleWidth(left, right string, width int) string {
	const middleLen = 1
	leftLen := displayWidth(left)
	rightLen := displayWidth(right)
	if leftLen+rightLen+middleLen > width {
		return " "
	}

	return " " + strings.Repeat(" ", width-(leftLen+middleLen+rightLen))
}

func PrintlnTo(w io.Writer, left, middle, right string) {
	if w == nil {
		w = os.Stdout
	}
	if isBackground {
		fmt.Fprintf(w, "\r\n%s%s%s\r\n", left, middle, right)
		return
	}

	fmt.Fprintf(w, "%s%s%s\r\n", left, middle, right)
}

func Println(left, middle, right string) {
	PrintlnTo(os.Stdout, left, middle, right)
}

func PrintlnNormalTo(w io.Writer, left, right string) {
	PrintlnTo(w, left, Middle(left, right), right)
}

func PrintlnNormal(left, right string) {
	PrintlnNormalTo(os.Stdout, left, right)
}

func PrintlnOkTo(w io.Writer, format string, args ...any) {
	content := fmt.Sprintf(format, args...)
	middle := Middle(content, "[ok]")
	PrintlnTo(w, color.Green(content), middle, fmt.Sprintf("[%s]", color.Green("ok")))
}

func PrintlnOk(format string, args ...any) {
	PrintlnOkTo(os.Stdout, format, args...)
}

func PrintlnFailureTo(w io.Writer, format string, args ...any) {
	content := fmt.Sprintf(format, args...)
	middle := Middle(content, "[failure]")
	PrintlnTo(w, color.Red(content), middle, fmt.Sprintf("[%s]", color.Red("failure")))
}

func PrintlnFailure(format string, args ...any) {
	PrintlnFailureTo(os.Stdout, format, args...)
}
