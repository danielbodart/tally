// Package player shows a view.Book on a player: a remote with its own
// screen (docs/harmony-remote.md, "The screen is a player"). It draws the
// book into the blocks of package wire, and gives them to a session of
// package link.
//
// Show only keeps the newest book and wakes the drawer. So the engine
// never waits, and a book that a newer one replaced is never drawn.
package player

import (
	"context"
	"math"
	"math/rand/v2"
	"sync"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// Vectors gives the shapes of an SVG: a *raster.Rasterizer.
type Vectors interface {
	Vectors(svg string, scale float64) ([]raster.Placed, error)
}

// Input is what a person does on the player, or a change of the link: a
// module.Touch, a module.Key, a module.Pointer, a module.Tilt or a Found, or
// a link.Connected, link.Battery, link.Lost, link.WrongVersion or link.Dropped.
type Input any

// Found tells that a person ended the alert of Find.
type Found struct{}

var keyKinds = map[wire.Kind]module.KeyKind{
	wire.KeyPress: module.KeyPress, wire.KeyHold: module.KeyHold,
	wire.KeyRepeat: module.KeyRepeat, wire.KeyRelease: module.KeyRelease,
}

// keptPages is how many ids of pages the adapter knows. A touch can come
// from a page that is not the newest one.
const keptPages = 1000

// Player is the adapter of one player.
type Player struct {
	drawer  *drawer
	session *link.Session
	out     func(Input)
	log     func(string)
	dirty   chan struct{} // the drawer has work

	mu     sync.Mutex
	newest view.Book
	layout *theme.Layout    // of the next drawing, or nil for the same one
	names  map[wire.ID]byte // the Name of each page that tally sent
}

// New makes the adapter of the player at a carrier. out gets the inputs one
// at a time. It must be fast, and it may call Show. log writes one line.
func New(r render.Renderer, v Vectors, c link.Carrier, clk clock.Clock, out func(Input), log func(string)) *Player {
	p := &Player{drawer: newDrawer(r, v, log), out: out, log: log, dirty: make(chan struct{}, 1), names: map[wire.ID]byte{}}
	p.session = link.New(c, clk, byte(rand.IntN(256)), p.input)
	return p
}

// Show makes a book the newest one. It never blocks. The book must not
// change after this.
func (p *Player) Show(b view.Book) {
	p.mu.Lock()
	p.newest = b
	p.mu.Unlock()
	p.redraw()
}

// SetLayout draws the newest book again with another layout. It never
// blocks.
func (p *Player) SetLayout(l theme.Layout) {
	p.mu.Lock()
	p.layout = &l
	p.mu.Unlock()
	p.redraw()
}

func (p *Player) redraw() {
	select {
	case p.dirty <- struct{}{}:
	default:
	}
}

// Fail makes the player tell that a hard key failed: it buzzes. It never
// waits.
func (p *Player) Fail() { p.session.Buzz(wire.BuzzFail) }

// Buzz gives one or two short pulses. It never waits.
func (p *Player) Buzz(times int) {
	if times == 1 {
		p.session.Buzz(wire.BuzzOnce)
	} else if times > 1 {
		p.session.Buzz(wire.BuzzTwice)
	}
}

// Find starts or stops the alert that makes the player easy to find: it
// vibrates and flashes. It never waits.
func (p *Player) Find(on bool) {
	if on {
		p.session.Buzz(wire.BuzzFind)
	} else {
		p.session.Buzz(wire.BuzzStop)
	}
}

// Sticks shows the state of a gamepad page. It never waits.
func (p *Player) Sticks(s module.Sticks) {
	p.session.Sticks(wire.Sticks{X: unit8(s.X), Y: unit8(s.Y), ThumbX: unit8(s.ThumbX), ThumbY: unit8(s.ThumbY), Lit: s.Lit})
}

// unit8 gives a part of 1 as a byte.
func unit8(v float64) int8 { return int8(math.Round(min(max(v, -1), 1) * 127)) }

// Run draws and talks until ctx or the carrier ends. It closes the carrier.
func (p *Player) Run(ctx context.Context) {
	ctx, stop := context.WithCancel(ctx)
	drawn := make(chan struct{})
	go func() {
		defer close(drawn)
		for {
			select {
			case <-ctx.Done():
				return
			case <-p.dirty:
				p.draw()
			}
		}
	}()
	p.session.Run(ctx)
	stop()
	<-drawn
}

func (p *Player) draw() {
	p.mu.Lock()
	b, l := p.newest, p.layout
	p.layout = nil
	p.mu.Unlock()
	if l != nil {
		p.drawer.setLayout(*l)
	}
	d, ok := p.drawer.book(b)
	if !ok {
		return
	}
	p.mu.Lock()
	if len(p.names) > keptPages {
		clear(p.names)
	}
	for id, name := range d.pages {
		p.names[id] = name
	}
	p.mu.Unlock()
	p.session.Show(d.id, d.blocks)
}

func (p *Player) input(o link.Output) {
	if m, ok := o.(link.Pointer); ok {
		p.out(module.Pointer{X: m.X, Y: m.Y, Wheel: m.Wheel, Pan: m.Pan, Taps: m.Taps, Holds: m.Holds, Buttons: m.Buttons})
		return
	}
	if m, ok := o.(link.Tilt); ok {
		in := module.Tilt{Keys: m.Keys, Right: int(m.Right) * 4, Up: int(m.Up) * 4, Out: int(m.Out) * 4}
		for i, f := range m.Fingers {
			if f.X != 0 {
				in.Fingers[i] = module.Finger{Down: true, X: int(f.X) - 1, Y: int(f.Y) * 2}
			}
		}
		p.out(in)
		return
	}
	e, ok := o.(link.Event)
	switch {
	case !ok:
		p.out(o)
	case e.Kind == wire.Tap || e.Kind == wire.Hold:
		p.mu.Lock()
		name, ok := p.names[e.Page]
		p.mu.Unlock()
		if !ok {
			p.log("player: a touch on an unknown page")
			return
		}
		p.out(module.Touch{Page: name, Item: e.Touch, Hold: e.Kind == wire.Hold})
	case e.Kind == wire.Found:
		p.out(Found{})
	case keyKinds[e.Kind] != 0:
		p.mu.Lock()
		name := p.names[e.Page]
		p.mu.Unlock()
		p.out(module.Key{Code: e.Code, Kind: keyKinds[e.Kind], Page: name})
	}
}
