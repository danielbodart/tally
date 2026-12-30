package hid

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/look/view"
)

// fakeTarget writes what the module does with the computer.
type fakeTarget struct{ did []string }

func (c *fakeTarget) add(f string, a ...any) { c.did = append(c.did, fmt.Sprintf(f, a...)) }
func (c *fakeTarget) Move(x, y, wheel int)   { c.add("move %d %d %d", x, y, wheel) }
func (c *fakeTarget) Button(b int, d bool)   { c.add("button %d %v", b, d) }
func (c *fakeTarget) Type(k uint16, s bool)  { c.add("type %d %v", k, s) }
func (c *fakeTarget) Close()                 { c.add("close") }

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
	c.check(t, slices.Concat([]string{"move 5 -2 0", "move 0 0 1", "button 0 true", "button 0 false"}, right, right, right,
		[]string{"button 0 true", "move 1 0 0", "button 0 false", "button 1 true"})...)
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
	tap := func(cap string) {
		t.Helper()
		i := slices.IndexFunc(buttons, func(b button) bool { return b.cap == cap })
		if !s.Input(module.Touch{Page: 1, Item: byte(i + 1)}) {
			t.Errorf("%s ends the app", cap)
		}
	}
	tap("Shift")
	if len(books) != 2 || books[1].Pages[0].Items[shiftKey].Dim || !books[0].Pages[0].Items[shiftKey].Dim {
		t.Errorf("Shift is not bright: %d books", len(books))
	}
	tap("1") // Shift waits for a letter
	tap("A")
	tap("A")
	tap("?")
	if len(books) != 3 {
		t.Errorf("%d books, want 3", len(books))
	}
	s.Input(module.Touch{Page: 1, Item: 0})
	s.Input(module.Touch{Page: 1, Item: 200})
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

// The target opens with the first app, once, and closes with the module.
func TestTarget(t *testing.T) {
	c, opened, fail := &fakeTarget{}, 0, true
	m := New(Options{Open: func(func(string)) (Target, error) {
		if fail {
			return nil, errors.New("no access")
		}
		opened++
		return c, nil
	}})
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
	c.check(t)
	h.Close()
	c.check(t, "close")
	if opened != 1 {
		t.Errorf("opened %d times", opened)
	}
	if _, err := New(Options{}).Provides().Apps[0].Open(h, nil); err == nil {
		t.Error("an app opens with no target")
	}
}

func TestLogOnly(t *testing.T) {
	var logs []string
	c, err := LogOnly().Open(func(s string) { logs = append(logs, s) })
	if err != nil {
		t.Fatal(err)
	}
	c.Move(60, 0, 0)
	c.Move(1, -40, 0)
	c.Move(1, 0, -1)
	c.Button(0, true)
	c.Type(30, false)
	c.Close()
	want := []string{"hid: move 61 -40, wheel 0", "hid: move 1 0, wheel -1", "hid: button 0, down true", "hid: key 30, shift false"}
	if !slices.Equal(logs, want) {
		t.Errorf("%q, want %q", logs, want)
	}
}

func TestCodes(t *testing.T) {
	if slices.Contains(codes(), 0) {
		t.Error("the Shift key has no code of its own")
	}
}
