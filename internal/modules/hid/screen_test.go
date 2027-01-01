package hid

import (
	"context"
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

var pictures = flag.String("pictures", "", "write the pages as PNG files to this directory")

// The apps on the screen of a player: each key draws, and Shift and a
// swipe keep the page. With -pictures, a person can look at them.
func TestOnTheScreen(t *testing.T) {
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	ras, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Unix(1000, 0))
	net := playertest.NewNet(clk, 1, playertest.Faults{Delay: time.Millisecond})
	inputs := make(chan player.Input, 100)
	p := player.New(render.Renderer{M: m, Layout: theme.Defaults()}, ras, net.Tally(), clk,
		func(i player.Input) { inputs <- i }, func(s string) { t.Error(s) })
	remote := playertest.New(net.Player(), clk, 1)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	for _, run := range []func(context.Context){p.Run, remote.Run} {
		go func() { run(ctx); done <- struct{}{} }()
	}
	defer func() { stop(); <-done; <-done }()

	c := &fakeTarget{}
	s := OpenTrackpad(c, p.Show)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); runtime.Gosched() {
			select {
			case i := <-inputs:
				switch i.(type) {
				case module.Touch, module.Tilt, module.Key:
					s.Input(i)
				}
			default:
				clk.Advance(time.Millisecond)
			}
			if time.Now().After(end) {
				t.Fatalf("never: %s", what)
			}
		}
	}
	picture := func(name string, page, scroll int) *image.NRGBA {
		t.Helper()
		img, err := remote.Draw(ras, page, scroll, false)
		if err != nil {
			t.Fatal(err)
		}
		if *pictures != "" {
			f, err := os.Create(filepath.Join(*pictures, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		return img
	}
	shows := func(pages int) func() bool {
		return func() bool { all, _ := remote.Shown(); return len(all) == pages && remote.Keys() != nil }
	}
	until("the trackpad", shows(1))
	picture("trackpad", 0, 0)

	s = OpenGamepad(fakePad{c}, func(s string) { t.Error(s) }, p.Show)
	until("the gamepad", func() bool { all, _ := remote.Shown(); return len(all) == 1 && len(all[0].Items) == 12 })
	picture("gamepad", 0, 0)
	remote.Tilt(wire.Tilt{Keys: 1, Fingers: [2]wire.Finger{{X: 234, Y: 54}}})
	until("the hat and the stick", func() bool { return len(c.did) == 1 })
	c.check(t, "buttons 0x0, stick 0 -32767, right 0 0, arrows -1 0")

	s = OpenKeyboard(c, func(b view.Book) { p.Show(b) })
	until("the keyboard", shows(4))
	pages, _ := remote.Shown()
	if n := len(pages[0].Items); n != len(letters) || int(pages[0].Height) != (n+3)/4*58 {
		t.Errorf("letters: %d keys on %d px", n, pages[0].Height)
	}
	if n := len(pages[1].Items); n != len(numbers) || pages[1].Height > 294 {
		t.Errorf("numbers: %d keys on %d px: they must fit one screen", n, pages[1].Height)
	}
	low := int(pages[0].Height) - 294
	off := picture("letters", 0, 0)
	picture("letters-middle", 0, 5*58)
	picture("letters-end", 0, low)
	numbersOff := picture("numbers", 1, 0)
	picture("signs", 2, 0)
	picture("qwerty", 3, 0)
	if n := len(pages[3].Items); n != len(slices.Concat(qwerty...)) || pages[3].Height != view.BookHeight || pages[3].Bar != 0 {
		t.Errorf("sideways: %d keys on %d px", n, pages[3].Height)
	}

	before := remote.Book()
	remote.Open(0)
	remote.Touch(wire.Tap, 28)
	until("Shift is on", func() bool { return remote.Book() != before })
	if _, open := remote.Shown(); open != 0 {
		t.Error("Shift changes the page")
	}
	if slices.Equal(picture("letters-shift", 0, 0).Pix, off.Pix) {
		t.Error("the letters do not change")
	}
	picture("letters-middle-shift", 0, 5*58)
	picture("qwerty-shift", 3, 0)
	if !slices.Equal(picture("numbers-shift", 1, 0).Pix, numbersOff.Pix) {
		t.Error("Shift changes the numbers")
	}
	remote.Open(1)
	remote.Touch(wire.Tap, 11)
	until("a digit", func() bool { return len(c.did) == 1 })
	c.check(t, "type 11 false")
	remote.Open(0)
	remote.Touch(wire.Tap, 1)
	until("Shift is off", func() bool { return remote.Book() == before })
	c.check(t, "type 30 true")
	signsKey := slices.IndexFunc(pages[3].Items, func(i wire.Item) bool { return i.Touch == 29 })
	if signsKey < 0 {
		t.Fatal("no key for the signs")
	}
	remote.Open(3)
	remote.Touch(wire.Tap, 29)
	until("the signs", func() bool { return remote.Book() != before })
	picture("qwerty-signs", 3, 0)
	// The page that shows decides what an arrow is, with no touch on it.
	remote.Key(wire.KeyPress, core.KeyUp)
	until("an arrow", func() bool { return len(c.did) == 1 })
	c.check(t, "type 105 false")
	remote.Open(0)
	remote.Key(wire.KeyPress, core.KeyUp)
	until("an arrow", func() bool { return len(c.did) == 1 })
	c.check(t, "type 103 false")
}
