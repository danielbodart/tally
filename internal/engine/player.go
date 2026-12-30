package engine

import (
	"reflect"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// A player is a surface that shows pages and has hard keys, such as a
// Harmony remote (docs/harmony-remote.md). It does its own gestures and
// movements, so the engine gives it only the newest book and gets whole
// events. The page that shows is known only to the player: a touch names
// its page.
//
// A player shares the keys, the live source and the work queue with the
// deck. It has its own steps, app and failures, and its input does not
// go through the deck: it never wakes it.

// Player shows the books of one surface. Its methods never block.
type Player interface {
	// Show makes a book the newest one. The book does not change after
	// this.
	Show(b view.Book)
	// Fail tells that a press of a hard key failed.
	Fail()
}

// The events of a player for FeedPlayer, beside module.Touch, module.Key
// and module.Pointer.
type (
	// PlayerConnected tells that the player is there, or that it started
	// again: all its keys are up.
	PlayerConnected struct{}
	// PlayerLost tells that the player is silent, or sleeps.
	PlayerLost struct{}
)

// player is the state of one player.
type player struct {
	e   *Engine
	cfg *config.Surface
	out Player
	nav stepper

	home *playerPage
	// sources are what the player has for each source of the strip, by
	// its place in config.Strip.Sources. nil is nothing.
	sources []*playerSource
	// app is the app that is open, or nil.
	app *playerApp
	// turn and open are those of the book: open is the page that shows
	// after the end of an app.
	turn byte
	open int

	// repeating counts the presses that run of each hard key.
	repeating map[uint16]int
	// repeated tells that the key that is down did a repeat.
	repeated bool

	shown view.Book
	due   bool // a new book is on its way
}

// playerSource is what a player has for one source.
type playerSource struct {
	cfg   *config.SurfaceSource
	pages []*playerPage
}

// newPlayers makes the players of the surfaces of the config that the
// wiring gives.
func (e *Engine) newPlayers() {
	for i := range e.cfg.Surfaces {
		s := &e.cfg.Surfaces[i]
		if out := e.d.Players[s.Name]; out != nil {
			e.players = append(e.players, newPlayer(e, s, out))
		}
	}
}

func newPlayer(e *Engine, cfg *config.Surface, out Player) *player {
	p := &player{e: e, cfg: cfg, out: out, repeating: map[uint16]int{}}
	p.nav = stepper{e: e, keep: true, run: func(title string, a core.ActionRef) { p.run(title, a, nil) }}
	p.initPages()
	e.live.viewers = append(e.live.viewers, p.showSource)
	return p
}

func (p *player) start() {
	for _, i := range p.items() {
		i.start()
	}
	p.show()
}

func (p *player) stop() {
	p.closeApp()
	p.nav.stop()
	for _, i := range p.items() {
		i.warn.stop()
	}
}

// source gives what the player has for the live source, or nil.
func (p *player) source() *playerSource {
	if n := p.e.live.src; n >= 0 && n < len(p.sources) {
		return p.sources[n]
	}
	return nil
}

// showSource shows the page of the new live source. An app belongs to the
// page of the last one, so it ends.
func (p *player) showSource() {
	p.nav.stop()
	p.closeApp()
	p.open = 0
	p.show()
}

// show gives the player a new book, once for all the changes of now.
func (p *player) show() {
	if p.due {
		return
	}
	p.due = true
	p.e.post(func() {
		p.due = false
		if b := p.book(); !reflect.DeepEqual(b, p.shown) {
			p.shown = b
			p.out.Show(b)
		}
	})
}

func (p *player) book() view.Book {
	b := view.Book{Turn: p.turn, Open: p.open}
	if p.app != nil {
		b.Open = 0
		b.Pages, b.Keys = p.app.pages(), p.appKeys()
		return b
	}
	for _, pg := range p.pages() {
		b.Pages = append(b.Pages, pg.view())
	}
	for _, h := range p.hard() {
		b.Keys = append(b.Keys, hardView(h))
	}
	return b
}

// input takes an event of the player.
func (p *player) input(ev any) {
	switch ev := ev.(type) {
	case PlayerConnected, PlayerLost:
		p.nav.stop()
		p.closeApp()
		p.show()
	case module.Pointer:
		if p.app != nil {
			p.appInput(ev)
		}
	case module.Key:
		if ev.Kind == module.KeyPress || ev.Kind == module.KeyHold {
			p.e.clearMarks()
		}
		p.key(ev)
	case module.Touch:
		p.e.clearMarks()
		p.touch(ev)
	}
}

// log writes a line with the name of the surface.
func (p *player) log(msg string) { p.e.log(p.cfg.Name + ": " + msg) }

// playerPress is the reporter of a press of a player: a player shows no
// steps. failed, if it is not nil, runs when the press failed.
type playerPress struct{ failed func() }

func (playerPress) tookQueue(*press)                                     {}
func (playerPress) lostQueue(*press)                                     {}
func (playerPress) stepped(*press, string, core.StepStatus, core.Result) {}
func (r playerPress) ended(_ *press, res core.Result) {
	if res.Failed() && r.failed != nil {
		r.failed()
	}
}
