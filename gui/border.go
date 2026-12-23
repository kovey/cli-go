package gui

import (
	"regexp"
	"strings"
)

var (
	regChinese     = regexp.MustCompile(Reg_Chinese)
	regChineseSign = regexp.MustCompile(Reg_Chinese_Sign)
)

func IsChinese(text string) bool {
	return regChinese.MatchString(text) || regChineseSign.MatchString(text)
}

type Position byte

const (
	Position_Left_Up    Position = 1
	Position_Left       Position = 2
	Position_Right_Up   Position = 3
	Position_Right      Position = 4
	Position_Center     Position = 5
	Position_Up         Position = 6
	Position_Down       Position = 7
	Position_Left_Down  Position = 8
	Position_Right_Down Position = 9
)

type Border struct {
	Data string
	Len  int
	prev string
	suff string
}

func NewBorder(data string) *Border {
	b := &Border{Data: data}
	b.init()
	return b
}

func (b *Border) init() {
	b.Len = len(Border_Left_Up) + len(Border_Right_Up) + displayWidth(b.Data)
}

func (b *Border) Adjust(maxLen int) {
	b.prev = ""
	b.suff = ""
	if maxLen <= b.Len {
		return
	}

	sub := maxLen - b.Len
	b.prev = b.Data
	if sub > 1 {
		b.suff = strings.Repeat(b.Data, sub-1)
	}
}

func (b *Border) Text() string {
	if b == nil {
		return ""
	}

	return b.prev + b.Data + b.suff
}

func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		width++
		if IsChinese(string(r)) {
			width++
		}
	}

	return width
}
