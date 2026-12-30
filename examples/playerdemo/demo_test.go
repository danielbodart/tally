package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/view"
)

var pictures = flag.String("pictures", "", "write the pages as PNG files to this directory")

// fakeComputer writes what the demo does with the computer.
type fakeComputer struct{ did []string }

func (c *fakeComputer) add(f string, a ...any) { c.did = append(c.did, fmt.Sprintf(f, a...)) }
func (c *fakeComputer) Move(x, y, wheel int)   { c.add("move %d %d %d", x, y, wheel) }
func (c *fakeComputer) Button(b int, d bool)   { c.add("button %d %v", b, d) }
func (c *fakeComputer) Type(k uint16, s bool)  { c.add("type %d %v", k, s) }
func (c *fakeComputer) Close()                 {}

// room is the demo, the adapter and a player on a net with no faults.
type room struct {
	t      *testing.T
	clk    *clock.Fake
	net    *playertest.Net
	player *playertest.Player
	ras    *raster.Rasterizer
	demo   *demo
	pc     *fakeComputer
	inputs chan player.Input
}

func newRoom(t *testing.T) *room {
	t.Helper()
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	ras, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Unix(1000, 0))
	r := &room{t: t, clk: clk, ras: ras, pc: &fakeComputer{}, inputs: make(chan player.Input, 100),
		net: playertest.NewNet(clk, 1, playertest.Faults{Delay: time.Millisecond})}
	a := player.New(render.Renderer{M: m, Layout: look()}, ras, r.net.Tally(), clk,
		func(i player.Input) { r.inputs <- i }, func(s string) { t.Error(s) })
	r.player = playertest.New(r.net.Player(), clk, 1)
	r.demo = newDemo(r.pc, clk, a.Show, func(string, ...any) {})
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	for _, run := range []func(context.Context){a.Run, r.player.Run} {
		go func() { run(ctx); done <- struct{}{} }()
	}
	t.Cleanup(func() { stop(); <-done; <-done })
	r.demo.show()
	return r
}

// until moves the clock until ok, and does the work of the demo. The
// drawing has its own goroutine, so this also waits for that.
func (r *room) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); {
		select {
		case i := <-r.inputs:
			r.demo.input(i)
		case f := <-r.demo.due:
			f()
		default:
			r.clk.Advance(time.Millisecond)
			runtime.Gosched()
		}
		if time.Now().After(end) {
			r.t.Fatalf("never: %s", what)
		}
	}
}

// at waits for an open page with this name.
func (r *room) at(name byte) wire.Page {
	r.t.Helper()
	var page wire.Page
	r.until(fmt.Sprintf("page %d is open", name), func() bool {
		pages, open := r.player.Shown()
		if pages != nil {
			page = pages[open]
		}
		return pages != nil && page.Name == name
	})
	return page
}

func (r *room) tap(item byte) { r.player.Touch(wire.Tap, item) }

// does waits until the computer did all of want, and nothing else.
func (r *room) does(want ...string) {
	r.t.Helper()
	r.until(fmt.Sprintf("%q; it did %q", want, r.pc.did), func() bool { return len(r.pc.did) >= len(want) })
	if !slices.Equal(r.pc.did, want) {
		r.t.Fatalf("did %q, want %q", r.pc.did, want)
	}
	r.pc.did = nil
}

func (r *room) picture(name string, page, scroll int, alt bool) *image.NRGBA {
	r.t.Helper()
	img, err := r.player.Draw(r.ras, page, scroll, alt)
	if err != nil {
		r.t.Fatal(err)
	}
	if *pictures != "" {
		f, err := os.Create(filepath.Join(*pictures, name+".png"))
		if err != nil {
			r.t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			r.t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			r.t.Fatal(err)
		}
	}
	return img
}

func (r *room) loaded() { r.until("the keys", func() bool { return r.player.Keys() != nil }) }

func TestDemo(t *testing.T) {
	r := newRoom(t)
	r.at(pageSources)
	r.loaded()
	t.Logf("the first book: %d bytes to the player", r.net.ToPlayer())
	r.picture("sources", 0, 0, false)
	r.picture("sources-low", 0, 480-294, false)

	// A tap makes a source warm, then live.
	before := r.player.Book()
	r.tap(pc + 1)
	r.until("PC is warm", func() bool { return r.player.Book() != before })
	r.loaded()
	t.Logf("one state change: %d bytes to the player", r.net.ToPlayer())
	pages, _ := r.player.Shown()
	if len(pages) != 1 || pages[0].Items[pc].Motion != wire.Lap {
		t.Fatalf("pages %+v", pages)
	}
	r.picture("warming", 0, 480-294, false)
	r.picture("warming-ring", 0, 480-294, true)
	r.at(pageSource + pc)
	r.loaded()
	t.Logf("live, with a new page: %d bytes to the player", r.net.ToPlayer())
	r.picture("live", 0, 480-294, false)
	r.picture("pc", 1, 0, false)

	// The sound changes on its page.
	before = r.player.Book()
	r.tap(itemSound)
	r.until("the sound changes", func() bool { return r.player.Book() != before })
	r.at(pageSource + pc)
	r.net.ToPlayer()

	// The trackpad.
	r.tap(itemTrackpad)
	r.at(pageTrackpad)
	r.loaded()
	t.Logf("the trackpad: %d bytes to the player", r.net.ToPlayer())
	r.picture("trackpad", 0, 0, false)
	r.player.Point(func(p *wire.Pointer) { p.Taps = 9 }) // the base
	for range 5 {
		r.clk.Advance(time.Millisecond)
	}
	r.player.Point(func(p *wire.Pointer) { p.X += 5; p.Y -= 2 })
	r.player.Point(func(p *wire.Pointer) { p.Taps++ })
	r.player.Point(func(p *wire.Pointer) { p.Holds++ })
	r.player.Point(func(p *wire.Pointer) { p.Buttons = 1 })
	r.does("move 5 -2 0", "button 0 true", "button 0 false", "button 1 true", "button 1 false", "button 0 true")
	r.player.Key(wire.KeyPress, keyBack) // the button is still down
	r.at(pageSource + pc)
	r.does("button 0 false")

	// The keyboard.
	r.net.ToPlayer()
	r.tap(itemKeyboard)
	p := r.at(pageKeyboard)
	r.loaded()
	t.Logf("the keyboard: %d bytes to the player", r.net.ToPlayer())
	if p.Items[4].X != 0 || p.Items[4].Y != 58 || int(p.Height) != 14*58 {
		t.Errorf("fifth key at %d %d, height %d", p.Items[4].X, p.Items[4].Y, p.Height)
	}
	r.picture("keyboard", 0, 0, false)
	r.picture("keyboard-low", 0, 5*58, false)
	r.picture("keyboard-end", 0, 14*58-294, false)
	before = r.player.Book()
	r.tap(shiftKey + 1)
	r.until("Shift is on", func() bool { return r.player.Book() != before })
	r.picture("keyboard-shift", 0, 5*58, false)
	r.tap(1)
	r.tap(2)
	r.does("type 30 true", "type 48 false")
	r.until("Shift is off", func() bool { return r.player.Book() == before })
	r.player.Key(wire.KeyPress, keyBack)
	r.player.Key(wire.KeyRepeat, keyBack)
	r.player.Key(wire.KeyRelease, keyBack)
	r.player.Key(wire.KeyPress, keyOK)
	r.player.Key(wire.KeyPress, keyPlay)
	r.player.Key(wire.KeyRepeat, keyLeft)
	r.does("type 14 false", "type 14 false", "type 28 false", "type 57 false", "type 105 false")
	r.at(pageKeyboard) // Back does not close it
	r.player.Key(wire.KeyPress, keyExit)
	r.at(pageSource + pc)

	// All off needs a hold.
	r.player.Open(0)
	r.player.Touch(wire.Hold, allOff+1)
	r.until("all is off", func() bool { pages, _ := r.player.Shown(); return len(pages) == 1 })
	r.at(pageSources)
}

// The keys type what they show.
func TestButtons(t *testing.T) {
	if buttons[shiftKey].cap != "Shift" {
		t.Fatalf("the Shift key is %q", buttons[shiftKey].cap)
	}
	caps := ""
	for _, b := range buttons {
		if len(b.cap) == 1 {
			caps += b.cap
		}
		if b.code == 0 && b.cap != "Shift" {
			t.Errorf("%q has no code", b.cap)
		}
	}
	if want := "ABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890.,?!'-/@:;()&_+="; caps != want {
		t.Errorf("keys %q, want %q", caps, want)
	}
	for id, want := range map[byte]uint16{26 + 5: 2, 26 + 14: 11} { // 1 and 0
		c := &fakeComputer{}
		d := newDemo(c, clock.NewFake(time.Unix(0, 0)), func(view.Book) {}, func(string, ...any) {})
		d.typeKey(id)
		if got := c.did[0]; got != fmt.Sprintf("type %d false", want) {
			t.Errorf("item %d: %s, want %d", id, got, want)
		}
	}
}
