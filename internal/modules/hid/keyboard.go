package hid

import (
	"slices"
	"strings"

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
	cap   string // a letter is lower case here
	code  uint16
	shift bool // the character needs Shift
	dim   bool
}

func (b button) letter() bool { return len(b.cap) == 1 && b.cap[0] >= 'a' && b.cap[0] <= 'z' }

// The codes below are those of a UK keyboard: the computer must have the
// UK layout. They are key positions, not characters. On a US layout, @, ",
// # and £ give other characters.

// letters are the keys of the first page, from the top left.
var letters = []button{
	{cap: "a", code: 30}, {cap: "b", code: 48}, {cap: "c", code: 46}, {cap: "d", code: 32},
	{cap: "e", code: 18}, {cap: "f", code: 33}, {cap: "g", code: 34}, {cap: "h", code: 35},
	{cap: "i", code: 23}, {cap: "j", code: 36}, {cap: "k", code: 37}, {cap: "l", code: 38},
	{cap: "m", code: 50}, {cap: "n", code: 49}, {cap: "o", code: 24}, {cap: "p", code: 25},
	{cap: "q", code: 16}, {cap: "r", code: 19}, {cap: "s", code: 31}, {cap: "t", code: 20},
	{cap: "u", code: 22}, {cap: "v", code: 47}, {cap: "w", code: 17}, {cap: "x", code: 45},
	{cap: "y", code: 21}, {cap: "z", code: 44}, {cap: "Space", code: codeSpace, dim: true}, {cap: "Shift", code: codeShift, dim: true},
	{cap: "Delete", code: codeBackspace, dim: true}, {cap: "Enter", code: codeEnter, dim: true}, {cap: ".", code: 52}, {cap: ",", code: 51},
	{cap: "?", code: 53, shift: true}, {cap: "!", code: 2, shift: true}, {cap: "'", code: 40}, {cap: "-", code: 12},
	{cap: "/", code: 53}, {cap: "@", code: 40, shift: true}, {cap: ":", code: 39, shift: true}, {cap: ";", code: 39},
	{cap: "(", code: 10, shift: true}, {cap: ")", code: 11, shift: true}, {cap: "&", code: 8, shift: true}, {cap: "_", code: 12, shift: true},
	{cap: "+", code: 13, shift: true}, {cap: "=", code: 13}, {cap: "\"", code: 3, shift: true}, {cap: "#", code: 43},
	{cap: "£", code: 4, shift: true}, {cap: "%", code: 6, shift: true},
}

// numbers are the keys of the second page.
var numbers = []button{
	{cap: "1", code: 2}, {cap: "2", code: 3}, {cap: "3", code: 4},
	{cap: "4", code: 5}, {cap: "5", code: 6}, {cap: "6", code: 7},
	{cap: "7", code: 8}, {cap: "8", code: 9}, {cap: "9", code: 10},
	{cap: ".", code: 52}, {cap: "0", code: 11}, {cap: "Delete", code: codeBackspace, dim: true},
}

// The names of the pages.
const (
	pageLetters byte = iota + 1
	pageNumbers
)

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
		keys := letters
		if in.Page == pageNumbers {
			keys = numbers
		}
		if i := int(in.Item) - 1; i >= 0 && i < len(keys) {
			s.touch(keys[i])
		}
	}
	return true
}

func (s *keyboard) touch(b button) {
	was := s.shift
	if b.code == codeShift {
		s.shift = !s.shift
	} else {
		s.target.Type(b.code, b.shift || b.letter() && s.shift)
		s.shift = s.shift && !b.letter()
	}
	if s.shift != was {
		s.show(s.book())
	}
}

// Close does nothing: each key goes up at once.
func (s *keyboard) Close() {}

// book gives the letters, four in a row on a page that scrolls, and the
// numbers, which fill the screen. While Shift is on, its key is bright and
// the letters are capitals.
func (s *keyboard) book() view.Book {
	out := view.Book{Pages: []view.Page{s.page(pageLetters, "Keyboard", letters, 4, 58), s.page(pageNumbers, "Numbers", numbers, 3, 73)},
		Keys: []view.HardKey{{Code: core.KeyOK, Short: true}, {Code: core.KeyPlay, Short: true}}}
	for _, c := range []uint16{core.KeyUp, core.KeyDown, core.KeyLeft, core.KeyRight, core.KeyBack} {
		out.Keys = append(out.Keys, view.HardKey{Code: c, Short: true, Repeats: true})
	}
	return out
}

func (s *keyboard) page(name byte, title string, keys []button, across, h int) view.Page {
	w := view.BookWidth / across
	p := view.Page{Name: name, Title: title}
	for i, b := range keys {
		it := view.Item{ID: byte(i + 1), X: i % across * w, Y: i / across * h, W: w, H: h, Cap: b.cap, Dim: b.dim}
		if s.shift && b.letter() {
			it.Cap = strings.ToUpper(b.cap)
		}
		if s.shift && b.code == codeShift {
			it.Dim = false
		}
		p.Items = append(p.Items, it)
	}
	return p
}

// codes gives the codes of all keys that the keyboard can type.
func codes() []uint16 {
	var out []uint16
	for _, b := range slices.Concat(letters, numbers) {
		out = append(out, b.code)
	}
	for _, c := range typed {
		out = append(out, c)
	}
	return out
}
