package gui

import (
	"fmt"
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

func Println(left, middle, right string) {
	if isBackground {
		fmt.Printf("\r\n%s%s%s\r\n", left, middle, right)
		return
	}

	fmt.Printf("%s%s%s\r\n", left, middle, right)
}

func PrintlnNormal(left, right string) {
	Println(left, Middle(left, right), right)
}

func PrintlnOk(format string, args ...any) {
	content := fmt.Sprintf(format, args...)
	middle := Middle(content, "[ok]")
	Println(color.Green(content), middle, fmt.Sprintf("[%s]", color.Green("ok")))
}

func PrintlnFailure(format string, args ...any) {
	content := fmt.Sprintf(format, args...)
	middle := Middle(content, "[failure]")
	Println(color.Red(content), middle, fmt.Sprintf("[%s]", color.Red("failure")))
}
