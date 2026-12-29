package engine

import (
	"math"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/status"
	"github.com/danielbodart/tally/internal/view"
)

// warner shows the failure face for WarnFor after a failed press, turn
// or ATEM toggle. Each failure starts the time again. Status failures do
// not warn.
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
// one waiting ring and warns once.
func (e *Engine) pressThenRefresh(i int, press config.Action, w *warner, src *binding) {
	if press == nil {
		src.refresh(nil)
		return
	}
	end := e.beginBusy(i, busyFrom)
	e.do(*press, func(r core.Result) {
		end()
		if r.Failed() {
			e.logFailures(e.keyName(i)+" press", r)
			w.warn()
		}
		src.refresh(nil)
	})
}

// commandKey is the generic key: it shows the state of its status.
type commandKey struct {
	e   *Engine
	i   int
	k   *config.CommandKey
	now state.State
	src *binding
	w   warner
	// flash shows PRESS ON HEADSET on the mic key, and HEADSET OFF or
	// BLUETOOTH MODE (as hint tells) on the output key, for WarnFor.
	flash warner
	hint  headsetHint
}

func newCommandKey(e *Engine, i int, k *config.CommandKey) *commandKey {
	c := &commandKey{e: e, i: i, k: k}
	c.w = warner{e: e, redraw: c.draw}
	c.flash = warner{e: e, redraw: c.draw}
	return c
}

// took takes a new state of the status. A failed status gives the
// default state. A face with an image loads it; the face without it
// shows until then.
func (c *commandKey) took(s state.State) {
	c.now = s
	if c.k.Headset.Role == config.HeadsetOutput {
		c.e.headsetStatus(s)
	}
	c.draw()
	c.e.loadImage(face.Image(c.k.Face, s), func(url string) {
		if face.Image(c.k.Face, c.now) == url {
			c.draw()
		}
	})
}

// draw draws the face of the state, with the overlays of the modules.
// The headset faces come over them.
//
// TODO(step 8): the headset faces are the headset module's overlays.
func (c *commandKey) draw() {
	f := c.e.overlayKey(c.e.keyName(c.i), face.Select(c.k.Face, c.k.States, c.now), c.now,
		face.SelectState(c.k.States, c.now))
	switch c.k.Headset.Role {
	case config.HeadsetOutput:
		f = status.HeadsetFace(c.k, f, c.now, c.e.hs.now)
		switch {
		case c.flash.on && c.hint == hintBluetooth:
			f = status.BluetoothMode(f)
		case c.flash.on:
			f = status.HeadsetOff(f)
		}
	case config.HeadsetMic:
		f = status.MicFace(c.k, c.now, c.e.hs.now, c.e.hs.active, c.flash.on, f)
	}
	if cover := c.e.image(face.Image(c.k.Face, c.now)); cover != "" {
		f.HasBackground = true
		f.Background = view.Background{Image: cover, Overlay: c.k.Face.ImageOverlay}
	}
	c.e.drawFace(c.i, f, c.w.on)
}

func (c *commandKey) start() {
	c.src = c.e.bindStatus(c.k.Status, c.k.Refresh, c.took)
}

func (c *commandKey) refreshStatus() { c.src.refresh(nil) }
func (c *commandKey) warnNow()       { c.w.warn() }

func (c *commandKey) press() {
	if c.k.Headset.Role == config.HeadsetMic && c.e.refuseMicPress(c.e.keyName(c.i)+" press") {
		return
	}
	if c.k.Headset.Role == config.HeadsetOutput && c.e.refuseOutputPress(c) {
		return
	}
	c.e.pressThenRefresh(c.i, c.k.Press, &c.w, c.src)
}

func (c *commandKey) stop() {
	c.w.stop()
	c.flash.stop()
}

func (c *commandKey) gestures() (long, double bool) {
	return c.k.LongPress != nil, c.k.DoubleTap != nil
}
func (c *commandKey) longPress() { c.e.pressThenRefresh(c.i, c.k.LongPress, &c.w, c.src) }
func (c *commandKey) doubleTap() { c.e.pressThenRefresh(c.i, c.k.DoubleTap, &c.w, c.src) }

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

// atemKey follows the fade to black of an ATEM switcher and toggles it.
type atemKey struct {
	e     *Engine
	i     int
	k     *config.AtemKey
	state provider.FadeState
	fade  provider.Fade
	w     warner
}

func newAtemKey(e *Engine, i int, k *config.AtemKey) *atemKey {
	a := &atemKey{e: e, i: i, k: k, state: provider.FadeOffline}
	a.w = warner{e: e, redraw: a.draw}
	return a
}

func (a *atemKey) start() {
	if a.e.d.Fade == nil {
		return
	}
	a.fade = a.e.d.Fade(a.k.Host)
	states := a.fade.States()
	go func() {
		for st := range states {
			s := st.State
			a.e.post(func() {
				if s != a.state {
					a.state = s
					a.draw()
				}
			})
		}
	}()
}

func (a *atemKey) draw() { a.e.drawFace(a.i, status.AtemFace(a.k, a.state), a.w.on) }

// press toggles the fade. There is no refresh: the state change comes
// from the switcher.
func (a *atemKey) press() {
	failed := func(msg string) {
		a.e.log(a.e.keyName(a.i) + ": " + msg)
		a.w.warn()
	}
	if a.fade == nil {
		failed("atem " + a.k.Host + " is offline")
		return
	}
	f, ctx := a.fade, a.e.ctx
	end := a.e.beginBusy(a.i, busyFrom)
	a.e.spawn(func() func() {
		if err := f.Toggle(ctx); err != nil {
			return func() { end(); failed(err.Error()) }
		}
		return end
	})
}

func (a *atemKey) stop() {
	a.w.stop()
	if a.fade != nil {
		_ = a.fade.Close()
	}
}

// dialControl runs a dial's commands and shows its panel.
type dialControl struct {
	e   *Engine
	i   int
	d   *config.Dial
	now state.State
	// at is the time of now, for the progress of a playing track.
	at     time.Time
	ticker *clock.Ticker
	src    *binding
	turns  *core.Coalescer
	w      warner
}

func newDialControl(e *Engine, i int, d *config.Dial) *dialControl {
	c := &dialControl{e: e, i: i, d: d}
	c.w = warner{e: e, redraw: c.draw}
	var aim func(target float64, done func())
	if d.Headset.Role == config.HeadsetMix {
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
			c.e.log(c.e.dialName(c.i) + ": the panel shows no position; cannot follow the ChatMix wheel")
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
	if !panel.Readable(c.d.Panel.Kind, s) && !always {
		return false
	}
	c.now = s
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
	c.e.doVars(a, vars, func(r core.Result) {
		if r.Failed() {
			c.e.logFailures(c.e.dialName(c.i)+" "+what, r)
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
	if c.d.Headset.Role == config.HeadsetMic && c.e.refuseMicPress(c.e.dialName(c.i)+" press") {
		return
	}
	if c.d.Press != nil {
		c.act(*c.d.Press, nil, "press", nil)
	}
}

func (c *dialControl) view() view.Panel {
	elapsed := 0.0
	if c.d.Panel.Kind == panel.NowPlaying {
		// Whole milliseconds, as Date.now() gave them.
		elapsed = float64(c.e.d.Clock.Now().UnixMilli()-c.at.UnixMilli()) / 1000
	}
	p := c.e.overlayPanel(c.e.dialName(c.i), panel.View(c.d.Panel, c.now, elapsed), c.now)
	p.Last, p.Warn = c.i == config.DialCount-1, c.w.on
	return p
}

func (c *dialControl) draw() { c.e.drawPanel(c.i, c.view()) }
func (c *dialControl) start() {
	c.src = c.e.bindStatus(c.d.Status, c.d.Refresh, func(s state.State) { c.accept(s, true) })
}

func (c *dialControl) refreshStatus() { c.src.refresh(nil) }
func (c *dialControl) warnNow()       { c.w.warn() }

func (c *dialControl) stop() {
	c.w.stop()
	if c.ticker != nil {
		c.ticker.Stop()
		c.ticker = nil
	}
}
