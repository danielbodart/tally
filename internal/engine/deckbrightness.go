package engine

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/jsfmt"
)

// The deck brightness is built in: the action and the source
// core.Brightness. The level is part of the look, as in the
// configuration mode, so the engine saves it with Deps.Save, and the
// next start reads it from the overrides. The sleep does not change the
// level: the surface sends 0 while the deck sleeps, and the level again
// at the wake.
//
// While the configuration mode shows, the mode owns the brightness: it
// shows its own preview. The action then only records the new level,
// and the level applies when the mode ends. If the person changed the
// brightness in the mode and saved it, the mode's level wins: it is the
// newest choice of a person.

const (
	// saveAfter is the quiet time after the last change of the
	// brightness before the engine saves it. So a fast turn of a dial
	// writes the file once.
	saveAfter = time.Second
	// DimLevel is the dim level of "toggle" with no level.
	DimLevel = 10
)

// brightness is the state of the built-in brightness.
type brightness struct {
	// emits are the emits of the open sources, by id.
	emits map[int]func(state.State)
	next  int
	// bright is the level before a toggle dimmed the deck, or 0.
	bright float64
	// saving tells that a save waits for saveAfter.
	saving bool
	// held tells that the action set the level pending while the
	// configuration mode showed.
	held    bool
	pending float64
	timer   clock.Timer
	gen     int
}

// initBrightness gives the built-in action and source.
func (d *deck) initBrightness() {
	d.bright.emits = map[int]func(state.State){}
	d.e.actions[core.Brightness] = brightnessAction{d}
	d.e.sources[core.Brightness] = brightnessSource{d}
}

// brightnessState is the state of the source: "on", with the level.
func (d *deck) brightnessState() state.State {
	return state.New("on", "level", jsfmt.String(d.e.look.Brightness))
}

// setBrightness sets the level on the loop: the deck shows it, the
// sources emit it and a save follows.
func (d *deck) setBrightness(level float64) {
	level = max(0, min(100, level))
	if d.mode != nil {
		d.bright.held, d.bright.pending = true, level
		return
	}
	if level == d.e.look.Brightness {
		return
	}
	d.e.look.Brightness = level
	d.surface.SetBrightness(int(level))
	d.emitBrightness()
	d.saveSoon()
}

// level gives the level that the action changes: the pending level while
// the configuration mode shows, else the level of the look.
func (d *deck) level() float64 {
	if d.bright.held {
		return d.bright.pending
	}
	return d.e.look.Brightness
}

// leftMode applies the level that the action recorded while the
// configuration mode showed, unless a saved edit in the mode changed
// the level.
func (d *deck) leftMode(edited bool) {
	b := &d.bright
	if !b.held {
		return
	}
	b.held = false
	if !edited {
		d.setBrightness(b.pending)
	}
}

// emitBrightness emits the level now on each open source.
func (d *deck) emitBrightness() {
	s := d.brightnessState()
	for _, emit := range d.bright.emits {
		emit(s)
	}
}

// saveSoon saves the look saveAfter after the last call.
func (d *deck) saveSoon() {
	b := &d.bright
	b.gen++
	if b.timer != nil {
		b.timer.Stop()
	}
	b.saving = true
	g := b.gen
	b.timer = d.e.after(saveAfter, func() {
		if g == b.gen {
			d.saveNow()
		}
	})
}

// saveNow saves the look if a save waits.
func (d *deck) saveNow() {
	b := &d.bright
	if !b.saving {
		return
	}
	b.saving = false
	b.gen++
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	if d.e.d.Save == nil {
		return
	}
	if err := d.e.d.Save(d.e.look); err != nil {
		d.e.log(core.Brightness + ": cannot save: " + err.Error())
	}
}

// brightnessAction is the action core.Brightness.
type brightnessAction struct{ deck *deck }

func (a brightnessAction) Do(ctx context.Context, _ core.Exec, args []string) core.Result {
	change, err := parseBrightness(args)
	if err != nil {
		return core.Result{Code: 2, Stderr: err.Error()}
	}
	var s state.State
	if !a.deck.e.onLoop(ctx, func() {
		a.deck.setBrightness(change(a.deck))
		s = state.New("on", "level", jsfmt.String(a.deck.level()))
	}) {
		return core.Result{Code: 1, Stderr: "stopped"}
	}
	return core.Result{State: &s}
}

// parseBrightness reads the arguments of the action: "+N", "-N", a
// level, or "toggle" with an optional dim level. It gives the new level
// as a function of the deck, for the loop.
func parseBrightness(args []string) (func(d *deck) float64, error) {
	const usage = `needs "+N", "-N", a level from 0 to 100, or "toggle" with an optional dim level`
	if len(args) == 0 || len(args) > 2 {
		return nil, errors.New(core.Brightness + " " + usage)
	}
	num := func(s string) (float64, bool) {
		n, err := strconv.ParseFloat(s, 64)
		return n, err == nil && n >= 0 && n <= 100
	}
	if args[0] == "toggle" {
		dim := float64(DimLevel)
		if len(args) == 2 {
			n, ok := num(args[1])
			if !ok {
				return nil, errors.New(core.Brightness + " toggle: the dim level must be from 0 to 100")
			}
			dim = n
		}
		return func(d *deck) float64 { return d.toggleBrightness(dim) }, nil
	}
	if len(args) != 1 {
		return nil, errors.New(core.Brightness + " " + usage)
	}
	a := args[0]
	if strings.HasPrefix(a, "+") || strings.HasPrefix(a, "-") {
		n, ok := num(a[1:])
		if !ok {
			return nil, errors.New(core.Brightness + " " + usage)
		}
		if a[0] == '-' {
			n = -n
		}
		return func(d *deck) float64 { return d.level() + n }, nil
	}
	n, ok := num(a)
	if !ok {
		return nil, errors.New(core.Brightness + " " + usage)
	}
	return func(*deck) float64 { return n }, nil
}

// toggleBrightness gives the level of a toggle: the dim level from a
// brighter level, else the level before the last dim (or the level of
// the config).
func (d *deck) toggleBrightness(dim float64) float64 {
	b := &d.bright
	if l := d.level(); l > dim {
		b.bright = l
		return dim
	}
	for _, l := range []float64{b.bright, d.base.Brightness} {
		if l > dim {
			return l
		}
	}
	return 100
}

// brightnessSource is the source core.Brightness.
type brightnessSource struct{ deck *deck }

func (s brightnessSource) Open(_ core.Env, emit func(state.State)) core.Handle {
	b := &s.deck.bright
	id := b.next
	b.next++
	b.emits[id] = emit
	emit(s.deck.brightnessState())
	return brightnessHandle{deck: s.deck, id: id, emit: emit}
}

type brightnessHandle struct {
	deck *deck
	id   int
	emit func(state.State)
}

// Refresh emits the level now. The emit posts, so done comes after it.
func (h brightnessHandle) Refresh(done func()) {
	h.emit(h.deck.brightnessState())
	if done != nil {
		h.deck.e.post(done)
	}
}

func (h brightnessHandle) Close() { delete(h.deck.bright.emits, h.id) }
