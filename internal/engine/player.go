package engine

import (
	"reflect"
	"slices"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/theme"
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
	// Find starts or stops the alert that makes the player easy to find.
	Find(on bool)
	// Sticks shows the state of a gamepad page.
	Sticks(s module.Sticks)
	// Buzz gives one or two short pulses.
	Buzz(times int)
	// SetLayout draws every book again with another layout.
	SetLayout(l theme.Layout)
}

// The events of a player for FeedPlayer, beside module.Touch, module.Key,
// module.Pointer and module.Tilt.
type (
	// PlayerConnected tells that the player is there, or that it started
	// again: all its keys are up.
	PlayerConnected struct{}
	// PlayerLost tells that the player is silent, or sleeps.
	PlayerLost struct{}
	// PlayerFound tells that a person ended the alert of Find.
	PlayerFound struct{}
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
	// turn is that of the book. open is the name of the page that the player
	// opens at a new turn, and when the page that it shows goes.
	turn, open byte
	progress   progress
	// rings counts the rings of the items: see view.Item.
	rings byte

	// repeating counts the presses that run of each hard key.
	repeating map[uint16]int
	// repeated tells that the key that is down did a repeat.
	repeated bool

	// there tells that the player is connected. alert is its alert that
	// runs, or nil: see find.go.
	there bool
	alert *alert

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
	p := &player{e: e, cfg: cfg, out: out, repeating: map[uint16]int{}, rings: workRing}
	p.nav = stepper{e: e, keep: true, run: func(title string, a core.ActionRef) { p.run(title, a, nil) }}
	p.initPages()
	p.open = p.home.name
	e.live.viewers = append(e.live.viewers, p.showSource)
	e.work.viewers = append(e.work.viewers, p.followWork)
	return p
}

func (p *player) start() {
	for _, i := range p.items() {
		i.start()
	}
	p.show()
}

func (p *player) stop() {
	p.endFind(core.Result{})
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
	if p.open == progressPage {
		p.progress.back = p.home.name
	} else {
		p.open = p.home.name
	}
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
	b := view.Book{Turn: p.turn, Stay: p.works(), App: p.app != nil}
	if p.app != nil {
		b.Pages, b.Keys = p.app.pages(), p.appKeys()
		return b
	}
	for n, pg := range p.pages() {
		b.Pages = append(b.Pages, pg.view())
		if n == 0 && p.working() {
			// Beside the sources, so that it slides in from there.
			b.Pages = append(b.Pages, p.progressView())
		}
	}
	b.Open = max(0, slices.IndexFunc(b.Pages, func(pg view.Page) bool { return pg.Name == p.open }))
	for _, h := range p.hard() {
		b.Keys = append(b.Keys, hardView(h))
	}
	return b
}

// input takes an event of the player.
func (p *player) input(ev any) {
	switch ev := ev.(type) {
	case PlayerFound:
		p.endFind(core.Result{})
	case PlayerConnected, PlayerLost:
		_, p.there = ev.(PlayerConnected)
		if p.there {
			p.endFind(startedAgain) // it does not know the alert
		} else {
			p.endFind(noLink)
		}
		p.nav.stop()
		p.closeApp()
		p.show()
	case module.Pointer, module.Tilt:
		if p.app != nil {
			p.appInput(ev)
		}
	case module.Key:
		if ev.Kind == module.KeyPress || ev.Kind == module.KeyHold {
			p.e.clearFailures()
		}
		p.key(ev)
	case module.Touch:
		p.e.clearFailures()
		p.touch(ev)
	}
}

// log writes a line with the name of the surface.
func (p *player) log(msg string) { p.e.log(p.cfg.Name + ": " + msg) }

// playerPress is the reporter of a press of a player. from is the name of
// the page that it was on, or 0 for a hard key. failed, if it is not nil,
// runs when the press failed.
type playerPress struct {
	p      *player
	from   byte
	failed func()
}

func (r playerPress) began(pr *press) { r.p.follow(pr, r.from) }

func (r playerPress) ended(pr *press, res core.Result) {
	r.p.follow(pr, r.from) // with no progress, a failure takes the work queue now
	if res.Failed() && r.failed != nil {
		r.failed()
	}
}
