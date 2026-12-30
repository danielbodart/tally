package hid

import (
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// The Linux key codes of a computer keyboard.
const (
	codeBackspace, codeEnter, codeShift, codeSpace = 14, 28, 42, 57
	codeUp, codeLeft, codeRight, codeDown          = 103, 105, 106, 108
)

// button is one key of the keyboard on the screen.
type button struct {
	cap    string
	code   uint16
	shift  bool // the character needs Shift
	letter bool
	dim    bool
}

// buttons are the keys of the keyboard, from the top left. The codes are
// those of a US keyboard. A UK one gives the same characters, but for @.
var buttons = makeButtons()

// shiftKey is the index of the Shift key in buttons.
const shiftKey = 27

func makeButtons() []button {
	var out []button
	for i, code := range []uint16{30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38, 50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45, 21, 44} {
		out = append(out, button{cap: string(rune('A' + i)), code: code, letter: true})
	}
	out = append(out, button{cap: "Space", code: codeSpace, dim: true}, button{cap: "Shift", dim: true},
		button{cap: "Delete", code: codeBackspace, dim: true}, button{cap: "Enter", code: codeEnter, dim: true})
	for i := range uint16(10) { // 1 to 9, then 0
		out = append(out, button{cap: string(rune('0' + (i+1)%10)), code: 2 + i})
	}
	return append(out, []button{
		{cap: ".", code: 52}, {cap: ",", code: 51}, {cap: "?", code: 53, shift: true}, {cap: "!", code: 2, shift: true},
		{cap: "'", code: 40}, {cap: "-", code: 12}, {cap: "/", code: 53}, {cap: "@", code: 3, shift: true},
		{cap: ":", code: 39, shift: true}, {cap: ";", code: 39}, {cap: "(", code: 10, shift: true}, {cap: ")", code: 11, shift: true},
		{cap: "&", code: 8, shift: true}, {cap: "_", code: 12, shift: true}, {cap: "+", code: 13, shift: true}, {cap: "=", code: 13},
	}...)
}

// typed gives what the hard keys type while the keyboard is open.
var typed = map[uint16]uint16{
	core.KeyUp: codeUp, core.KeyDown: codeDown, core.KeyLeft: codeLeft, core.KeyRight: codeRight,
	core.KeyOK: codeEnter, core.KeyBack: codeBackspace, core.KeyPlay: codeSpace,
}

type keyboard struct {
	target Target
	show   func(view.Book)
	shift  bool // for the next letter only
}

// OpenKeyboard opens the keyboard for a target. Its end does not close the
// target.
func OpenKeyboard(t Target, show func(view.Book)) module.Session {
	s := &keyboard{target: t, show: show}
	show(s.book())
	return s
}

func (s *keyboard) Input(in any) bool {
	switch in := in.(type) {
	case module.Key:
		if code, ok := typed[in.Code]; ok && (in.Kind == module.KeyPress || in.Kind == module.KeyRepeat) {
			s.target.Type(code, false)
		}
	case module.Touch:
		s.touch(int(in.Item) - 1)
	}
	return true
}

func (s *keyboard) touch(i int) {
	if i < 0 || i >= len(buttons) {
		return
	}
	was := s.shift
	if b := buttons[i]; i == shiftKey {
		s.shift = !s.shift
	} else {
		s.target.Type(b.code, b.shift || b.letter && s.shift)
		s.shift = s.shift && !b.letter
	}
	if s.shift != was {
		s.show(s.book())
	}
}

// Close does nothing: each key goes up at once.
func (s *keyboard) Close() {}

// book gives four keys in a row, on one page that scrolls. The Shift key
// is bright while it is on.
func (s *keyboard) book() view.Book {
	const across, w, h = 4, 60, 58
	p := view.Page{Name: 1, Title: "Keyboard"}
	for i, b := range buttons {
		p.Items = append(p.Items, view.Item{ID: byte(i + 1), X: i % across * w, Y: i / across * h, W: w, H: h,
			Cap: b.cap, Dim: b.dim && !(i == shiftKey && s.shift)})
	}
	out := view.Book{Pages: []view.Page{p}, Keys: []view.HardKey{{Code: core.KeyOK, Short: true}, {Code: core.KeyPlay, Short: true}}}
	for _, c := range []uint16{core.KeyUp, core.KeyDown, core.KeyLeft, core.KeyRight, core.KeyBack} {
		out.Keys = append(out.Keys, view.HardKey{Code: c, Short: true, Repeats: true})
	}
	return out
}

// codes gives the codes of all keys that the keyboard can type.
func codes() []uint16 {
	out := []uint16{codeShift}
	for _, b := range buttons {
		if b.code != 0 {
			out = append(out, b.code)
		}
	}
	for _, c := range typed {
		out = append(out, c)
	}
	return out
}
