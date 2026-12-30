package engine

import (
	"math"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// warner shows the failure face for WarnFor after a failed press or
// turn. Each failure starts the time again. Status failures do not
// warn.
type warner struct {
	e      *Engine
	on     bool
	timer  clock.Timer
	gen    int
	redraw func()
}

func (w *warner) warn() {
	w.on = true
	if w.timer != nil {
		w.timer.Stop()
	}
	w.gen++
	g := w.gen
	w.timer = w.e.after(WarnFor*time.Millisecond, func() {
		if g != w.gen {
			return
		}
		w.on = false
		w.timer = nil
		w.redraw()
	})
	w.redraw()
}

func (w *warner) stop() {
	w.gen++
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
}

// drawFace draws a face. warn makes it the FAILED face; a face that is
// a Warn face already (a refused press) stays one.
func (e *Engine) drawFace(i int, f view.Face, warn bool) {
	f.Warn = f.Warn || warn
	e.drawKey(i, view.Key{Kind: view.KeyFace, Face: f})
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
	end := e.beginBusy(c.i, busyFrom)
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
	e.runPress(name, *press, nil, func(r core.Result, stopped bool) {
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
	e *Engine
	i int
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

func newCommandKey(e *Engine, i int, name string, k *config.CommandKey) *commandKey {
	c := &commandKey{e: e, i: i, name: name, k: k}
	c.w = warner{e: e, redraw: c.draw}
	c.refusal = warner{e: e, redraw: c.draw}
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
	c.e.drawFace(c.i, f, warn)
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
func (c *commandKey) shown() bool { return c.e.keys[c.i] == control(c) }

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
		c.endBusy = c.e.beginBusy(c.i, 0)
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

// image gives the data URI of an image that the art cache has, or "".
func (e *Engine) image(url string) string {
	if url == "" || e.d.Art == nil {
		return ""
	}
	uri, _ := e.d.Art.Peek(url)
	return uri
}

// loadImage loads an image that the art cache does not have yet, and
// calls loaded on the loop when it came.
func (e *Engine) loadImage(url string, loaded func(url string)) {
	if url == "" || e.d.Art == nil {
		return
	}
	if _, ok := e.d.Art.Peek(url); ok {
		return
	}
	e.d.Art.Get(url, func(uri string) {
		e.post(func() {
			if uri != "" {
				loaded(url)
			}
		})
	})
}

// dialControl runs a dial's commands and shows its panel.
type dialControl struct {
	e *Engine
	i int
	// name is the slot of the dial: its id, else "dial i" ("<page> dial
	// i" on a page).
	name string
	d    *config.Dial
	now  state.State
	// at is the time of now, for the progress of a playing track.
	at     time.Time
	ticker *clock.Ticker
	src    *binding
	turns  *core.Coalescer
	w      warner
	// The cursor of a list dial: see list.go.
	cursor   int
	browsing bool
	idle     discardTimer
	// live tells, by value, that an item of a list is live (its status
	// in List.Live has the state "live"). nil is no live dots.
	live map[string]bool
}

func newDialControl(e *Engine, i int, name string, d *config.Dial) *dialControl {
	c := &dialControl{e: e, i: i, name: name, d: d}
	c.w = warner{e: e, redraw: c.draw}
	// A balance dial with a turn can aim: Host.Aim, for the ChatMix
	// wheel of the headset.
	var aim func(target float64, done func())
	if d.Panel.Kind == panel.Balance && d.Turn != nil {
		aim = c.aim
	}
	c.turns = core.NewCoalescer(func(ticks int, done func()) {
		if d.Turn == nil {
			done()
			return
		}
		c.act(*d.Turn, TurnVars(d.Directions, d.Step, ticks), "turn", done)
	}, aim)
	return c
}

// aim turns a balance dial to a position, for the ChatMix wheel: one
// turn command, with a step of the distance from the position that the
// panel shows. A left turn moves the position up (the marker to the
// left), as the panel draws it. When the panel shows no position, the
// status runs first.
func (c *dialControl) aim(target float64, done func()) {
	from, ok := panel.BalanceOf(c.now)
	if !ok {
		c.src.refresh(func() {
			if from, ok := panel.BalanceOf(c.now); ok {
				c.turnTo(from, target, done)
				return
			}
			c.e.log(c.name + ": the panel shows no position; cannot follow the ChatMix wheel")
			done()
		})
		return
	}
	c.turnTo(from, target, done)
}

func (c *dialControl) turnTo(from, target float64, done func()) {
	delta := target - from
	if delta == 0 {
		done()
		return
	}
	ticks := 1
	if delta > 0 {
		ticks = -1
	}
	c.act(*c.d.Turn, TurnVars(c.d.Directions, math.Abs(delta), ticks), "ChatMix", done)
}

// accept takes a state as the new state if the panel can read it, or
// always if asked to. It tells if it took it.
func (c *dialControl) accept(s state.State, always bool) bool {
	if c.d.List != nil && len(c.d.List.Items) > 0 {
		s = listOfItems(c.d.List, s)
	}
	if !panel.Readable(c.d.Panel.Kind, s) && !always {
		return false
	}
	c.now = s
	c.followList()
	if c.d.Panel.Kind == panel.NowPlaying {
		c.at = c.e.d.Clock.Now()
		c.tick()
	}
	c.draw()
	return true
}

// tick moves the progress bar once a second while something plays.
func (c *dialControl) tick() {
	t, ok := panel.TrackOf(c.now)
	playing := ok && t.Status == "playing" && t.HasLength
	if playing && c.ticker == nil {
		var r *clock.Ticker
		r = clock.Every(c.e.d.Clock, tickEvery, func() {
			c.e.post(func() {
				if c.ticker == r {
					c.draw()
				}
			})
		})
		c.ticker = r
	}
	if !playing && c.ticker != nil {
		c.ticker.Stop()
		c.ticker = nil
	}
}

// act runs a press or turn command. The helpers print the new state; if
// this one did not, the status runs. The output counts even after a
// failure, if the panel can read it.
func (c *dialControl) act(a core.ActionRef, vars core.Vars, what string, done func()) {
	run := c.e.doVars
	if what == "press" || what == "select" {
		// A press shows its steps on the strip; a turn does not.
		run = func(a core.ActionRef, vars core.Vars, then func(core.Result)) {
			c.e.runPress(title(&c.d.Panel.Label, c.name), a, vars, func(r core.Result, stopped bool) {
				if stopped {
					// A newer press stopped it: no failure to show.
					r = core.Result{Name: r.Name}
				}
				then(r)
			})
		}
	}
	run(a, vars, func(r core.Result) {
		if r.Failed() {
			c.e.logFailures(c.name+" "+what, r)
			c.w.warn()
		}
		if r.State == nil || !c.accept(*r.State, false) {
			c.src.refresh(done)
			return
		}
		if done != nil {
			done()
		}
	})
}

// press runs the press command. A dial with none does nothing.
func (c *dialControl) press() {
	if c.e.refused(c.name, module.GesturePress, c.now) {
		return
	}
	if c.d.Big != nil {
		c.bigPress()
		return
	}
	if c.d.List != nil {
		c.selectItem()
		return
	}
	if c.d.Press != nil {
		c.act(*c.d.Press, nil, "press", nil)
	}
}

// turn takes the ticks of a turn: a list dial moves its cursor, any
// other dial runs its turn.
func (c *dialControl) turn(ticks int) {
	if c.d.Big != nil {
		c.bigTurn(ticks)
		return
	}
	if c.d.List != nil {
		c.scroll(ticks)
		return
	}
	c.turns.Add(ticks)
}

func (c *dialControl) view() view.Panel {
	elapsed := 0.0
	if c.d.Panel.Kind == panel.NowPlaying {
		// Whole milliseconds, as Date.now() gave them.
		elapsed = float64(c.e.d.Clock.Now().UnixMilli()-c.at.UnixMilli()) / 1000
	}
	v := panel.View(c.d.Panel, c.now, elapsed)
	if c.d.List != nil {
		var live func(string) bool
		if c.live != nil {
			live = func(value string) bool { return c.live[value] }
		}
		v.List = panel.ListView(c.d.Panel, c.now, c.cursor, c.browsing, live)
	}
	p := c.e.overlayPanel(c.name, v, c.now)
	p.Last, p.Warn = c.i == config.DialCount-1, c.w.on
	return p
}

func (c *dialControl) draw() {
	if c.e.dials[c.i] == c {
		c.e.drawPanel(c.i, c.view())
	}
}
func (c *dialControl) start() {
	c.src = c.e.bindStatus(c.d.Status, c.d.Refresh, func(s state.State) { c.accept(s, true) })
	if c.d.List == nil || len(c.d.List.Live) == 0 {
		return
	}
	c.live = map[string]bool{}
	for _, it := range c.d.List.Live {
		c.e.bindStatus(it.Status, nil, func(s state.State) {
			if live := s.Name == config.LiveState; live != c.live[it.Value] {
				c.live[it.Value] = live
				c.draw()
			}
		})
	}
}

func (c *dialControl) binding() *binding { return c.src }
func (c *dialControl) warnNow()          { c.w.warn() }

// flashFace shows the failure face of the panel: a dial has no face.
func (c *dialControl) flashFace(func(view.Face, module.Ctx) view.Face) { c.w.warn() }

func (c *dialControl) stop() {
	c.w.stop()
	c.idle.stop()
	if c.ticker != nil {
		c.ticker.Stop()
		c.ticker = nil
	}
}
