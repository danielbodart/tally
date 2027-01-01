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
}

// numbers are the keys of the second page.
var numbers = []button{
	{cap: "1", code: 2}, {cap: "2", code: 3}, {cap: "3", code: 4},
	{cap: "4", code: 5}, {cap: "5", code: 6}, {cap: "6", code: 7},
	{cap: "7", code: 8}, {cap: "8", code: 9}, {cap: "9", code: 10},
	{cap: ".", code: 52}, {cap: "0", code: 11}, {cap: "Delete", code: codeBackspace, dim: true},
}

// signs are the keys of the third page. The most used ones come first.
var signs = []button{
	{cap: ".", code: 52}, {cap: ",", code: 51}, {cap: "?", code: 53, shift: true}, {cap: "!", code: 2, shift: true},
	{cap: "'", code: 40}, {cap: "\"", code: 3, shift: true}, {cap: ":", code: 39, shift: true}, {cap: ";", code: 39},
	{cap: "-", code: 12}, {cap: "_", code: 12, shift: true}, {cap: "/", code: 53}, {cap: "@", code: 40, shift: true},
	{cap: "(", code: 10, shift: true}, {cap: ")", code: 11, shift: true}, {cap: "&", code: 8, shift: true}, {cap: "#", code: 43},
	{cap: "+", code: 13, shift: true}, {cap: "=", code: 13}, {cap: "*", code: 9, shift: true}, {cap: "%", code: 6, shift: true},
	{cap: "£", code: 4, shift: true}, {cap: "$", code: 5, shift: true}, {cap: "\\", code: 86}, {cap: "|", code: 86, shift: true},
	{cap: "<", code: 51, shift: true}, {cap: ">", code: 52, shift: true}, {cap: "[", code: 26}, {cap: "]", code: 27},
	{cap: "{", code: 26, shift: true}, {cap: "}", code: 27, shift: true}, {cap: "^", code: 7, shift: true}, {cap: "~", code: 43, shift: true},
	{cap: "`", code: 41}, {cap: "Space", code: codeSpace, dim: true}, {cap: "Delete", code: codeBackspace, dim: true}, {cap: "Enter", code: codeEnter, dim: true},
}

// The fourth page is a keyboard as on a phone, for a person who holds the
// surface sideways in two hands, with its top to the left. Its key codeSigns
// goes from the letters to the signs and back.
const codeSigns uint16 = 0xffff // no key of Linux

// wide is a key of a row, and its width in units of half a letter key.
type wide struct {
	button
	units int
}

// row gives keys for characters that other pages have.
func row(caps string) []wide {
	var out []wide
	for _, c := range caps {
		for _, b := range slices.Concat(letters, numbers, signs) {
			if b.cap == string(c) {
				out = append(out, wide{b, 2})
				break
			}
		}
	}
	return out
}

func word(cap string, code uint16, units int) []wide {
	return []wide{{button{cap: cap, code: code, dim: true}, units}}
}

const (
	rowUnits = 20
	// signsFrom is added to the ID of the signs, so that a late touch never
	// types a key of the other rows.
	signsFrom = 100
)

// qwerty are the rows of letters, and qwertySigns those of numbers and signs.
var (
	qwerty = [][]wide{row("qwertyuiop"), row("asdfghjkl"),
		slices.Concat(word("Shift", codeShift, 3), row("zxcvbnm"), word("Delete", codeBackspace, 3)),
		slices.Concat(word("?123", codeSigns, 3), row(","), word("Space", codeSpace, 9), row("."), word("Enter", codeEnter, 4))}
	qwertySigns = [][]wide{row("1234567890"), row("@#£_&-+()/"),
		slices.Concat(row("%*\"':;!?"), word("Delete", codeBackspace, 4)),
		slices.Concat(word("abc", codeSigns, 3), row(","), word("Space", codeSpace, 7), row(".="), word("Enter", codeEnter, 4))}
)

// The names of the pages.
const (
	pageLetters byte = iota + 1
	pageNumbers
	pageSigns
	pageQwerty
)

// typed gives what the hard keys type while the keyboard is open.
var typed = map[uint16]uint16{
	core.KeyUp: codeUp, core.KeyDown: codeDown, core.KeyLeft: codeLeft, core.KeyRight: codeRight,
	core.KeyOK: codeEnter, core.KeyBack: codeBackspace, core.KeyPlay: codeSpace,
}

// sideways gives the arrows as a person sees them who holds the surface
// sideways.
var sideways = map[uint16]uint16{
	core.KeyUp: codeLeft, core.KeyDown: codeRight, core.KeyLeft: codeDown, core.KeyRight: codeUp,
}

type keyboard struct {
	target Target
	show   func(view.Book)
	shift  bool // for the next letter only
	signs  bool // the sideways page shows the signs
	turned bool // the last touch was on the sideways page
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
		code, ok := typed[in.Code]
		if arrow, is := sideways[in.Code]; is && s.turned {
			code = arrow
		}
		if ok && (in.Kind == module.KeyPress || in.Kind == module.KeyRepeat) {
			s.target.Type(code, false)
		}
	case module.Touch:
		s.turned = in.Page == pageQwerty
		if b, ok := s.key(in.Page, int(in.Item)); ok {
			s.touch(b)
		}
	}
	return true
}

// key gives the key for a touch.
func (s *keyboard) key(page byte, id int) (b button, ok bool) {
	var keys []button
	switch page {
	case pageLetters:
		keys = letters
	case pageNumbers:
		keys = numbers
	case pageSigns:
		keys = signs
	case pageQwerty:
		rows := qwerty
		if id > signsFrom {
			rows, id = qwertySigns, id-signsFrom
		}
		for _, k := range slices.Concat(rows...) {
			keys = append(keys, k.button)
		}
	}
	if id < 1 || id > len(keys) {
		return b, false
	}
	return keys[id-1], true
}

func (s *keyboard) touch(b button) {
	shift, signs := s.shift, s.signs
	switch b.code {
	case codeShift:
		s.shift = !s.shift
	case codeSigns:
		s.signs = !s.signs
	default:
		s.target.Type(b.code, b.shift || b.letter() && s.shift)
		s.shift = s.shift && !b.letter()
	}
	if s.shift != shift || s.signs != signs {
		s.show(s.book())
	}
}

// Close does nothing: each key goes up at once.
func (s *keyboard) Close() {}

// book gives the pages side by side: the letters and the signs, four in a
// row on a page that scrolls, the numbers, which fill the screen, and the
// sideways page. While Shift is on, its key is bright and the letters are
// capitals.
func (s *keyboard) book() view.Book {
	out := view.Book{Pages: []view.Page{s.page(pageLetters, "Keyboard", letters, 4, 58), s.page(pageNumbers, "Numbers", numbers, 3, 73),
		s.page(pageSigns, "Signs", signs, 4, 58), s.qwerty()},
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
		p.Items = append(p.Items, s.item(b, i+1, view.Item{X: i % across * w, Y: i / across * h, W: w, H: h}))
	}
	return p
}

// qwerty gives the sideways page. Each row is in the middle.
func (s *keyboard) qwerty() view.Page {
	p := view.Page{Name: pageQwerty, Sideways: true}
	rows, id := qwerty, 1
	if s.signs {
		rows, id = qwertySigns, signsFrom+1
	}
	const unit = view.BookHeight / rowUnits
	h := view.BookWidth / len(rows)
	for n, row := range rows {
		x := rowUnits
		for _, k := range row {
			x -= k.units
		}
		x = x * unit / 2
		for _, k := range row {
			p.Items = append(p.Items, s.item(k.button, id, turned(x, n*h, k.units*unit, h)))
			x += k.units * unit
			id++
		}
	}
	return p
}

// item puts a key at a place.
func (s *keyboard) item(b button, id int, it view.Item) view.Item {
	it.ID, it.Cap, it.Dim = byte(id), b.cap, b.dim
	if s.shift && b.letter() {
		it.Cap = strings.ToUpper(b.cap)
	}
	if s.shift && b.code == codeShift {
		it.Dim = false
	}
	return it
}

// codes gives the codes of all keys that the keyboard can type.
func codes() []uint16 {
	var out []uint16
	for _, b := range slices.Concat(letters, numbers, signs) {
		out = append(out, b.code)
	}
	for _, c := range typed {
		out = append(out, c)
	}
	return out
}
