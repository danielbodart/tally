package engine

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// drawFace draws a face. warn makes it the FAILED face; a face that is
// a Warn face already (a refused press) stays one.
func (d *deck) drawFace(i int, f view.Face, warn bool) {
	f.Warn = f.Warn || warn
	d.drawKey(i, view.Key{Kind: view.KeyFace, Face: f})
}

// pressThenRefresh runs a key's press action, if any, warns if it
// fails, and then always runs the status again. A composite action shows
// one waiting ring and warns once. A key with the state "failed" keeps
// the failure mark after a failure (see failed.go); else it shows the
// failure face for WarnFor.
//
// A second press of a key whose press runs runs the action again. With
// a work queue, the new press stops the old one (see runPress). Without
// one, the two run side by side, and the end of the newest press tells
// the face.
func (c *commandKey) pressThenRefresh(press config.Action) {
	e := c.e
	if press == nil {
		c.src.refresh(nil)
		return
	}
	c.presses++
	n := c.presses
	end := e.deck.beginBusy(c.i, busyFrom)
	name := title(c.k.Face.Label, c.name)
	if c.k.Title != "" {
		name = c.k.Title
	}
	// Only a key with the running state draws at the start and the end.
	_, running := c.k.States.Lookup(config.RunningState)
	c.running++
	if running {
		c.draw()
	}
	e.runPress(c.deck, name, *press, nil, func(r core.Result, stopped bool) {
		end()
		c.running--
		if running {
			c.draw()
		}
		if r.Failed() && !stopped {
			e.logFailures(c.name+" press", r)
			_, mark := c.k.States.Lookup(config.FailedState)
			switch {
			case !mark:
				c.w.warn()
			case n == c.presses:
				c.markFailed()
			}
		}
		c.src.refresh(nil)
	})
}

// commandKey is the generic key: it shows the state of its status.
type commandKey struct {
	e    *Engine
	deck *deck
	i    int
	// name is the slot of the key: its id, else "key i" ("<page> key i"
	// on a page).
	name string
	k    *config.CommandKey
	now  state.State
	// has tells that the status gave a state.
	has bool
	src *binding
	w   warner
	// refusal shows the face of a refused press (refusalFace) for
	// WarnFor; see Engine.refused.
	refusal     warner
	refusalFace func(view.Face, module.Ctx) view.Face
	// endBusy ends the waiting ring of a busy state, or is nil.
	endBusy func()
	// running counts the presses of the key that run: the state
	// config.RunningState then shows, if the key has it.
	running int
	// presses counts the presses of the key: only the newest one sets
	// the failure mark.
	presses int
	// fail is the failure mark: the state config.FailedState shows.
	fail failMark
}

func newCommandKey(d *deck, i int, name string, k *config.CommandKey) *commandKey {
	c := &commandKey{e: d.e, deck: d, i: i, name: name, k: k}
	c.w = warner{e: d.e, redraw: c.draw}
	c.refusal = warner{e: d.e, redraw: c.draw}
	return c
}

// took takes a new state of the status. A failed status gives the
// default state. A face with an image loads it; the face without it
// shows until then.
func (c *commandKey) took(s state.State) {
	c.now, c.has = s, true
	c.followBusy()
	c.feedKeySource()
	c.draw()
	c.e.loadImage(face.Image(c.k.Face, s), func(url string) {
		if face.Image(c.k.Face, c.now) == url {
			c.draw()
		}
	})
}

// draw draws the face of the state, with the overlays of the modules,
// and the face of a refused press over them.
func (c *commandKey) draw() {
	now := c.now
	failed := false
	switch {
	case c.running > 0:
		if _, ok := c.k.States.Lookup(config.RunningState); ok {
			now = state.State{Name: config.RunningState, Values: c.now.Values}
		}
	case c.fail.on:
		now, failed = state.State{Name: config.FailedState, Values: c.now.Values}, true
	}
	selected := face.SelectState(c.k.States, now)
	f := c.e.overlayKey(c.i, c.name, c.k, face.Select(c.k.Face, c.k.States, now), now, selected)
	warn := c.w.on
	if failed {
		// The failure look: the border and the word of the warn face. The
		// word of the state, if it has one, takes the place of FAILED.
		warn, f.Reason = true, f.Sub
	}
	if c.refusal.on {
		if c.refusalFace == nil {
			warn = true
		} else {
			f = c.refusalFace(f, c.e.keyCtx(c.i, c.name, c.k, c.now, selected))
		}
	}
	if !c.shown() {
		return
	}
	if cover := c.e.image(face.Image(c.k.Face, c.now)); cover != "" {
		f.HasBackground = true
		f.Background = view.Background{Image: cover, Overlay: c.k.Face.ImageOverlay}
	}
	c.deck.drawFace(c.i, f, warn)
}

// feedKeySource emits the state of the key on its source
// (module.KeySource), if a module watches it: the name of the
// configured state that it picks, and its fields.
func (c *commandKey) feedKeySource() {
	b := c.e.bindings[module.KeySource(c.name).Key()]
	if b == nil {
		return
	}
	c.e.emitted(b, c.keyState())
}

// keyState is the state of the key's source: the name of the configured
// state that the state picks, and its fields.
func (c *commandKey) keyState() state.State {
	return state.State{Name: face.SelectState(c.k.States, c.now), Values: c.now.Values}
}

func (c *commandKey) flashFace(f func(view.Face, module.Ctx) view.Face) {
	c.refusalFace = f
	c.refusal.warn()
}

// shown tells if the key is on the page that shows.
func (c *commandKey) shown() bool { return c.deck.keys[c.i] == control(c) }

func (c *commandKey) start() {
	c.src = c.e.bindStatus(c.k.Status, c.k.Refresh, c.took)
}

func (c *commandKey) binding() *binding { return c.src }
func (c *commandKey) warnNow()          { c.w.warn() }

func (c *commandKey) press() {
	if c.e.refused(c.name, module.GesturePress, c.now) {
		return
	}
	c.pressThenRefresh(c.k.Press)
}

func (c *commandKey) stop() {
	c.w.stop()
	c.refusal.stop()
	c.fail.gen++
	if c.fail.timer != nil {
		c.fail.timer.Stop()
		c.fail.timer = nil
	}
	c.fail.on = false
	c.endBusy = nil // stopControls takes the rings away
}

// followBusy laps the waiting ring while the state is busy, such as a
// camera that starts.
func (c *commandKey) followBusy() {
	if !c.shown() {
		return
	}
	switch {
	case c.now.Busy && c.endBusy == nil:
		c.endBusy = c.deck.beginBusy(c.i, 0)
	case !c.now.Busy && c.endBusy != nil:
		c.endBusy()
		c.endBusy = nil
	}
}

// gestures: none in a quick state, such as a camera that is off: a tap
// acts at once on key down.
func (c *commandKey) gestures() (long, double bool) {
	if c.now.Quick {
		return false, false
	}
	return c.k.LongPress != nil, c.k.DoubleTap != nil
}
func (c *commandKey) longPress() {
	if !c.e.refused(c.name, module.GestureLongPress, c.now) {
		c.pressThenRefresh(c.k.LongPress)
	}
}

func (c *commandKey) doubleTap() {
	if !c.e.refused(c.name, module.GestureDoubleTap, c.now) {
		c.pressThenRefresh(c.k.DoubleTap)
	}
}
