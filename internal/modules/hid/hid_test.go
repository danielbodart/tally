package hid

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/look/view"
)

// fakeTarget writes what the module does with the computer.
type fakeTarget struct{ did []string }

func (c *fakeTarget) add(f string, a ...any)    { c.did = append(c.did, fmt.Sprintf(f, a...)) }
func (c *fakeTarget) Move(x, y, wheel, pan int) { c.add("move %d %d %d %d", x, y, wheel, pan) }
func (c *fakeTarget) Button(b int, d bool)      { c.add("button %d %v", b, d) }
func (c *fakeTarget) Type(k uint16, s bool)     { c.add("type %d %v", k, s) }
func (c *fakeTarget) Close()                    { c.add("close") }

// fakePad is a gamepad on the same list.
type fakePad struct{ *fakeTarget }

func (p fakePad) Set(s PadState) error {
	p.add("buttons %#x, stick %d %d, right %d %d, arrows %d %d", s.Buttons, s.X, s.Y, s.RX, s.RY, s.HatX, s.HatY)
	return nil
}
func (p fakePad) Close() error { p.add("gamepad closed"); return nil }

func (c *fakeTarget) check(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(c.did, want) {
		t.Errorf("did %q, want %q", c.did, want)
	}
	c.did = nil
}

func TestTrackpad(t *testing.T) {
	c := &fakeTarget{}
	var book view.Book
	s := OpenTrackpad(c, func(b view.Book) { book = b })
	if len(book.Pages) != 1 || !book.Pages[0].Pad {
		t.Fatalf("%+v", book)
	}
	for _, in := range []module.Pointer{{X: 5, Y: -2}, {Wheel: 1}, {Taps: 1}, {Holds: 9}, {Buttons: 1}, {X: 1, Buttons: 1}, {Buttons: 2}} {
		if !s.Input(in) {
			t.Errorf("%+v ends the app", in)
		}
	}
	right := []string{"button 1 true", "button 1 false"}
	c.check(t, slices.Concat([]string{"move 5 -2 0 0", "move 0 0 1 0", "button 0 true", "button 0 false"}, right, right, right,
		[]string{"button 0 true", "move 1 0 0 0", "button 0 false", "button 1 true"})...)
	if s.Input(module.Key{Code: core.KeyBack, Kind: module.KeyPress}) {
		t.Error("Back does not close it")
	}
	s.Close()
	c.check(t, "button 1 false")
}

func TestKeyboard(t *testing.T) {
	c := &fakeTarget{}
	books := []view.Book{}
	s := OpenKeyboard(c, func(b view.Book) { books = append(books, b) })
	tap := func(page byte, keys []button, cap string) {
		t.Helper()
		i := slices.IndexFunc(keys, func(b button) bool { return b.cap == cap })
		if !s.Input(module.Touch{Page: page, Item: byte(i + 1)}) {
			t.Errorf("%s ends the app", cap)
		}
	}
	caps := func(b view.Book) string {
		out := ""
		for _, i := range b.Pages[0].Items[:4] {
			out += i.Cap
		}
		return out
	}
	tap(1, letters, "Shift")
	const shift = 27
	if len(books) != 2 || caps(books[0]) != "abcd" || caps(books[1]) != "ABCD" ||
		!books[0].Pages[0].Items[shift].Dim || books[1].Pages[0].Items[shift].Dim {
		t.Fatalf("Shift does not show: %+v", books)
	}
	if books[0].Turn != books[1].Turn || !slices.EqualFunc(books[0].Pages, books[1].Pages, func(a, b view.Page) bool { return a.Name == b.Name }) {
		t.Error("Shift can change the page")
	}
	tap(2, numbers, "1") // Shift waits for a letter
	tap(1, letters, "a")
	tap(1, letters, "a")
	tap(3, signs, "?")
	if len(books) != 3 || caps(books[2]) != "abcd" {
		t.Errorf("%d books, want 3", len(books))
	}
	for _, page := range []byte{1, 2, 3, 4, 5} {
		s.Input(module.Touch{Page: page, Item: 0})
		s.Input(module.Touch{Page: page, Item: 200})
	}
	s.Input(module.Touch{Page: 2, Item: byte(len(numbers) + 1)})
	c.check(t, "type 2 false", "type 30 true", "type 30 false", "type 53 true")
	for _, k := range []module.KeyKind{module.KeyPress, module.KeyRepeat, module.KeyRelease} {
		if !s.Input(module.Key{Code: core.KeyBack, Kind: k}) {
			t.Error("Back ends the app")
		}
	}
	c.check(t, "type 14 false", "type 14 false")
	for _, k := range books[0].Keys {
		if _, ok := typed[k.Code]; !ok {
			t.Errorf("the key %d types nothing", k.Code)
		}
	}
	if len(books[0].Keys) != len(typed) {
		t.Errorf("%d hard keys, want %d", len(books[0].Keys), len(typed))
	}
	s.Close()
	c.check(t)
}

// The sideways page has the rows of a phone. Its keys fill the screen and do
// not overlap, and its arrows are as the person sees them.
func TestSidewaysKeyboard(t *testing.T) {
	c := &fakeTarget{}
	var book view.Book
	s := OpenKeyboard(c, func(b view.Book) { book = b })
	tap := func(cap string) {
		t.Helper()
		for _, i := range book.Pages[3].Items {
			if i.Cap == cap {
				s.Input(module.Touch{Page: 4, Item: i.ID})
				return
			}
		}
		t.Errorf("no key %s", cap)
	}
	rows := func() []string {
		t.Helper()
		out, area, ids := make([]string, 4), 0, map[byte]bool{}
		for n, i := range book.Pages[3].Items {
			out[(view.BookWidth-i.X-i.W)/60] += i.Cap
			area += i.W * i.H
			if i.X < 0 || i.Y < 0 || i.X+i.W > view.BookWidth || i.Y+i.H > view.BookHeight || ids[i.ID] {
				t.Errorf("the key %+v", i)
			}
			ids[i.ID] = true
			for _, o := range book.Pages[3].Items[:n] {
				if i.X < o.X+o.W && o.X < i.X+i.W && i.Y < o.Y+o.H && o.Y < i.Y+i.H {
					t.Errorf("%s is over %s", i.Cap, o.Cap)
				}
			}
		}
		if free := view.BookWidth*view.BookHeight - area; free != 0 && free != 32*60 { // both ends of the second row
			t.Errorf("%d px have no key", free)
		}
		return out
	}
	arrows := func(want ...string) {
		t.Helper()
		for _, k := range []uint16{core.KeyUp, core.KeyDown, core.KeyLeft, core.KeyRight} {
			s.Input(module.Key{Code: k, Kind: module.KeyPress})
		}
		c.check(t, want...)
	}
	arrows("type 103 false", "type 108 false", "type 105 false", "type 106 false")
	if got := rows(); !slices.Equal(got, []string{"qwertyuiop", "asdfghjkl", "ShiftzxcvbnmDelete", "?123,Space.Enter"}) {
		t.Errorf("letters %q", got)
	}
	late := book.Pages[3].Items[0].ID
	tap("Shift")
	tap("Q")
	tap("w")
	c.check(t, "type 16 true", "type 17 false")
	tap("?123")
	if got := rows(); !slices.Equal(got, []string{"1234567890", "@#£_&-+()/", "%*\"':;!?Delete", "abc,Space.=Enter"}) {
		t.Errorf("signs %q", got)
	}
	tap("1")
	tap("£")
	tap("Delete")
	s.Input(module.Touch{Page: 4, Item: late}) // sent before the signs came
	c.check(t, "type 2 false", "type 4 true", "type 14 false", "type 16 false")
	tap("abc")
	tap("Space")
	c.check(t, "type 57 false")
	arrows("type 105 false", "type 106 false", "type 108 false", "type 103 false")
	s.Input(module.Touch{Page: 1, Item: 1})
	c.check(t, "type 30 false")
	arrows("type 103 false", "type 108 false", "type 105 false", "type 106 false")
	if slices.Contains(codes(), codeSigns) {
		t.Error("the key for the signs is a key of Linux")
	}
}

// Each key types what it shows, on a UK keyboard.
func TestKeysOfAUKKeyboard(t *testing.T) {
	// The characters of the keys by their code, without and with Shift.
	uk := map[uint16]string{2: "1!", 3: "2\"", 4: "3£", 5: "4$", 6: "5%", 7: "6^", 8: "7&", 9: "8*", 10: "9(", 11: "0)", 12: "-_", 13: "=+",
		39: ";:", 40: "'@", 41: "`¬", 26: "[{", 27: "]}", 86: "\\|", 43: "#~", 51: ",<", 52: ".>", 53: "/?", codeSpace: "Space", codeShift: "Shift", codeBackspace: "Delete", codeEnter: "Enter"}
	for i, row := range map[uint16]string{16: "qwertyuiop", 30: "asdfghjkl", 44: "zxcvbnm"} {
		for n, l := range row {
			uk[i+uint16(n)] = string(l) + strings.ToUpper(string(l))
		}
	}
	for _, b := range slices.Concat(letters, numbers, signs) {
		want := uk[b.code]
		if r := []rune(want); len(r) == 2 {
			want = string(r[0])
			if b.shift {
				want = string(r[1])
			}
		}
		if b.cap != want {
			t.Errorf("the key %q types %q", b.cap, want)
		}
	}
}

// The target opens with the first app, once, and closes with the module.
func TestTarget(t *testing.T) {
	c, opened, fail := &fakeTarget{}, 0, true
	m := New(Options{Open: func(func(string)) (Target, error) {
		if fail {
			return nil, errors.New("no access")
		}
		opened++
		return c, nil
	}, Gamepad: func(func(string)) (Pad, error) { return fakePad{c}, nil }})
	h := modtest.New(time.Unix(0, 0))
	h.Mount(m, nil)
	apps := m.Provides().Apps
	open := func(i int) (s module.Session, err error) {
		h.OnLoop(func() { s, err = apps[i].Open(h, func(view.Book) {}) })
		return s, err
	}
	if _, err := open(0); err == nil || opened != 0 {
		t.Errorf("a target that fails: %v", err)
	}
	fail = false // the next try can work
	for i := range apps {
		s, err := open(i)
		if err != nil {
			t.Fatal(err)
		}
		h.OnLoop(s.Close)
	}
	// The gamepad goes away with its app, and the other two do not.
	c.check(t, released, "gamepad closed")
	h.Close()
	c.check(t, "close")
	if opened != 1 {
		t.Errorf("opened %d times", opened)
	}
	for _, a := range New(Options{}).Provides().Apps {
		if _, err := a.Open(h, nil); err == nil {
			t.Errorf("%s opens with no target", a.Name)
		}
	}
}

func TestLogOnly(t *testing.T) {
	var logs []string
	c, err := LogOnly().Open(func(s string) { logs = append(logs, s) })
	if err != nil {
		t.Fatal(err)
	}
	c.Move(60, 0, 0, 0)
	c.Move(1, -40, 0, 0)
	c.Move(1, 0, -1, 2)
	c.Button(0, true)
	c.Type(30, false)
	c.Close()
	g, err := LogOnly().Gamepad(func(s string) { logs = append(logs, s) })
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{0, 100, padReach / 2, padReach/2 + 100} {
		_ = g.Set(PadState{X: x, Buttons: 1})
	}
	want := []string{"hid: move 61 -40, wheel 0 0", "hid: move 1 0, wheel -1 2", "hid: button 0, down true", "hid: key 30, shift false",
		"hid: gamepad buttons 0x1, arrows 0 0, stick 0/4 0/4, right 0/4 0/4", "hid: gamepad buttons 0x1, arrows 0 0, stick 2/4 0/4, right 0/4 0/4"}
	if !slices.Equal(logs, want) {
		t.Errorf("%q, want %q", logs, want)
	}
}
