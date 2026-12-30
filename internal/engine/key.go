package engine

import (
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// The keys of the config. A keyModel is a key for all surfaces: the state
// of its status, the presses that run, the failure mark, and the overlays
// and guards of the modules. It does not know where the key shows. A
// surface has its own part for each key that it shows, and is a viewer of
// the model: the deck has deckKey.

// keyModel is the state of one key.
type keyModel struct {
	e *Engine
	// name is the slot of the key: its id, else "key i" ("<page> key i"
	// on a page).
	name string
	k    *config.CommandKey
	// viewers are the surfaces that show the key.
	viewers []keyViewer
	now     state.State
	// has tells that the status gave a state.
	has bool
	// later is a state that waits for the end of a press: see
	// live.onTheWay.
	later *state.State
	src   *binding
	w     warner
	// refusal shows the face of a refused press (refusalFace) for
	// WarnFor; see Engine.refused.
	refusal     warner
	refusalFace func(view.Face, module.Ctx) view.Face
	// running counts the presses of the key that run: the state
	// config.RunningState then shows, if the key has it.
	running int
	// presses counts the presses of the key: only the newest one sets
	// the failure mark.
	presses int
	// fail is the failure mark: the state config.FailedState shows.
	fail failMark
}

// keyViewer is a surface that shows a key.
type keyViewer interface {
	// draw tells that the face of the key can have changed: see
	// keyModel.face.
	draw()
	// wait tells that a press of the key runs, until end: the surface
	// shows that it waits if the press still runs after delay. It does
	// not draw. A busy state (state.State.Busy) comes with draw.
	wait(delay time.Duration) (end func())
}

func newKeyModel(e *Engine, name string, k *config.CommandKey) *keyModel {
	c := &keyModel{e: e, name: name, k: k}
	c.w = warner{e: e, redraw: c.draw}
	c.refusal = warner{e: e, redraw: c.draw}
	return c
}

// initKeys makes the model of every key: the config's own keys, then the
// keys of each page.
func (e *Engine) initKeys() {
	add := func(name string, k config.Key) {
		if k, ok := k.(*config.CommandKey); ok {
			e.keys = append(e.keys, newKeyModel(e, name, k))
		}
	}
	for i, k := range e.cfg.Keys {
		add(e.cfg.KeySlot(i), k)
	}
	for n, pg := range e.cfg.Pages {
		for i, k := range pg.Keys {
			add(e.cfg.PageKeySlot(n, i), k)
		}
	}
}

// key gives the model of a key by its slot, or nil.
func (e *Engine) key(slot string) *keyModel {
	for _, k := range e.keys {
		if k.name == slot {
			return k
		}
	}
	return nil
}

// draw makes each viewer draw the key again.
func (c *keyModel) draw() {
	for _, v := range c.viewers {
		v.draw()
	}
}

// wait makes each viewer show a wait: see keyViewer.
func (c *keyModel) wait(delay time.Duration) (end func()) {
	var ends []func()
	for _, v := range c.viewers {
		ends = append(ends, v.wait(delay))
	}
	return func() {
		for _, f := range ends {
			f()
		}
	}
}

// took takes a new state of the status. A failed status gives the
// default state. A face with an image loads it; the face without it
// shows until then.
func (c *keyModel) took(s state.State) {
	c.later = nil
	if c.e.live.onTheWay(c, s) {
		c.later = &s
		return
	}
	c.now, c.has = s, true
	c.feedKeySource()
	c.draw()
	c.e.loadImage(face.Image(c.k.Face, s), func(url string) {
		if face.Image(c.k.Face, c.now) == url {
			c.draw()
		}
	})
}

// takeLater takes the state that waits, if there is one.
func (c *keyModel) takeLater() {
	if c.later != nil {
		c.took(*c.later)
	}
}

// face gives the face of the state, with the overlays of the modules, and
// the face of a refused press over them. hold is the progress of a hold
// on the surface that shows it, 0 to 1. A failure is a Warn face.
func (c *keyModel) face(hold float64) view.Face {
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
	f := face.Select(c.k.Face, c.k.States, now)
	if os := c.e.overlays[c.name]; len(os) > 0 {
		x := c.ctx(now, selected, hold)
		for _, o := range os {
			if o.Key != nil {
				f = o.Key(f, x)
			}
		}
	}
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
			f = c.refusalFace(f, c.ctx(c.now, selected, hold))
		}
	}
	if cover := c.e.image(face.Image(c.k.Face, c.now)); cover != "" {
		f.HasBackground = true
		f.Background = view.Background{Image: cover, Overlay: c.k.Face.ImageOverlay}
	}
	// A face that is a Warn face already (a refused press) stays one.
	f.Warn = f.Warn || warn
	return f
}

// ctx is what the overlays and the refusals of the key see. selected is
// the configured state that the face uses.
func (c *keyModel) ctx(s state.State, selected string, hold float64) module.Ctx {
	x := c.e.overlayCtx(c.name, s, selected)
	x.Hold = hold
	x.Face = func(st state.State) view.Face { return face.Select(c.k.Face, c.k.States, st) }
	x.Base = face.Select(c.k.Face, nil, state.State{})
	return x
}

// feedKeySource emits the state of the key on its source
// (module.KeySource), if a module watches it: the name of the
// configured state that it picks, and its fields.
func (c *keyModel) feedKeySource() {
	b := c.e.bindings[module.KeySource(c.name).Key()]
	if b == nil {
		return
	}
	c.e.emitted(b, c.keyState())
}

// keyState is the state of the key's source: the name of the configured
// state that the state picks, and its fields.
func (c *keyModel) keyState() state.State {
	return state.State{Name: face.SelectState(c.k.States, c.now), Values: c.now.Values}
}

func (c *keyModel) flashFace(f func(view.Face, module.Ctx) view.Face) {
	c.refusalFace = f
	c.refusal.warn()
}

func (c *keyModel) start() {
	c.src = c.e.bindStatus(c.k.Status, c.k.Refresh, c.took)
}

func (c *keyModel) binding() *binding { return c.src }
func (c *keyModel) warnNow()          { c.w.warn() }

func (c *keyModel) stop() {
	c.w.stop()
	c.refusal.stop()
	c.fail.gen++
	if c.fail.timer != nil {
		c.fail.timer.Stop()
		c.fail.timer = nil
	}
	c.fail.on = false
}

// gestures: none in a quick state, such as a camera that is off: a tap
// acts at once on key down.
func (c *keyModel) gestures() (long, double bool) {
	if c.now.Quick {
		return false, false
	}
	return c.k.LongPress != nil, c.k.DoubleTap != nil
}

// press, longPress and doubleTap run the action of a gesture, unless a
// guard refuses it. by is the surface of the press.
func (c *keyModel) press(by reporter)     { c.act(by, module.GesturePress, c.k.Press) }
func (c *keyModel) longPress(by reporter) { c.act(by, module.GestureLongPress, c.k.LongPress) }
func (c *keyModel) doubleTap(by reporter) { c.act(by, module.GestureDoubleTap, c.k.DoubleTap) }

func (c *keyModel) act(by reporter, gesture string, a config.Action) {
	if !c.e.refused(c.name, gesture, c.now) {
		c.pressThenRefresh(by, a)
	}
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
func (c *keyModel) pressThenRefresh(by reporter, press config.Action) {
	e := c.e
	if press == nil {
		c.src.refresh(nil)
		return
	}
	c.presses++
	n := c.presses
	end := c.wait(busyFrom)
	name := title(c.k.Face.Label, c.name)
	if c.k.Title != "" {
		name = c.k.Title
	}
	// Only a key with the running state draws at the start and the end.
	_, running := c.k.States.Lookup(config.RunningState)
	c.running++
	e.live.switchTo(c)
	if running {
		c.draw()
	}
	e.runPress(by, name, *press, nil, func(r core.Result, stopped bool) {
		end()
		c.running--
		e.live.pressEnded(c)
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
