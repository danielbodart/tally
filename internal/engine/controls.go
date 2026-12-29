package engine

import (
	"math"
	"strconv"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/provider"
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

// runStatus runs a status (a command or the built-in "media") and gives
// the result to then, on the loop.
func (e *Engine) runStatus(s config.Status, then func(provider.Result)) {
	e.spawn(func() func() {
		r := status.Run(e.ctx, s, e.d.Runner, e.d.Media)
		return func() { then(r) }
	})
}

func (e *Engine) showStatus(s config.Status) []string { return status.Show(s, e.d.Media) }

// drawFace draws a face. warn makes it the FAILED face; a face that is
// a Warn face already (a refused press) stays one.
func (e *Engine) drawFace(i int, f view.Face, warn bool) {
	f.Warn = f.Warn || warn
	e.drawKey(i, view.Key{Kind: view.KeyFace, Face: f})
}

// pressThenRefresh runs a key's press command, if any, warns if it
// fails, and then always runs the status again.
func (e *Engine) pressThenRefresh(i int, press config.Argv, w *warner, refresh *core.Serial) {
	if press == nil {
		refresh.Run(nil)
		return
	}
	end := e.beginBusy(i, busyFrom)
	e.run(press, func(r provider.Result) {
		end()
		if r.Code != 0 {
			e.log(failure("key "+strconv.Itoa(i)+" press", press, r))
			w.warn()
		}
		refresh.Run(nil)
	})
}

// commandKey shows the state its status command prints.
type commandKey struct {
	e       *Engine
	i       int
	k       *config.CommandKey
	stdout  string
	status  reporter
	refresh *core.Serial
	w       warner
	// flash shows PRESS ON HEADSET on the mic key, and HEADSET OFF or
	// BLUETOOTH MODE (as hint tells) on the output key, for WarnFor.
	flash warner
	hint  headsetHint
}

func newCommandKey(e *Engine, i int, k *config.CommandKey) *commandKey {
	c := &commandKey{e: e, i: i, k: k}
	c.w = warner{e: e, redraw: c.draw}
	c.flash = warner{e: e, redraw: c.draw}
	c.refresh = core.NewSerial(func(done func()) {
		if !k.Status.IsSet() {
			done()
			return
		}
		e.runStatus(k.Status, func(r provider.Result) {
			c.status.result(e.log, "key "+strconv.Itoa(i)+" status", e.showStatus(k.Status), r)
			// Also on a failure: empty output shows the default state.
			c.stdout = r.Stdout
			if k.Headset.Role == config.HeadsetOutput {
				e.headsetStatus(c.stdout)
			}
			c.draw()
			done()
		})
	})
	return c
}

func (c *commandKey) draw() {
	var f view.Face
	switch c.k.Headset.Role {
	case config.HeadsetOutput:
		f = status.HeadsetFace(c.k, c.stdout, c.e.hs.now)
		switch {
		case c.flash.on && c.hint == hintBluetooth:
			f = status.BluetoothMode(f)
		case c.flash.on:
			f = status.HeadsetOff(f)
		}
	case config.HeadsetMic:
		f = status.MicFace(c.k, c.stdout, c.e.hs.now, c.e.hs.active, c.flash.on, c.e.missing(c.k), c.e.rec)
	default:
		f = status.KeyFace(c.k, c.stdout, c.e.missing(c.k), c.e.rec)
	}
	c.e.drawFace(c.i, f, c.w.on)
}

func (c *commandKey) start() { c.e.follow(c.refresh, c.k.Status, c.k.Refresh) }

func (c *commandKey) press() {
	if c.k.Headset.Role == config.HeadsetMic && c.e.refuseMicPress(keyName(c.i)+" press") {
		return
	}
	if c.k.Headset.Role == config.HeadsetOutput && c.e.refuseOutputPress(c) {
		return
	}
	c.e.pressThenRefresh(c.i, c.k.Press, &c.w, c.refresh)
}

func (c *commandKey) stop() {
	c.w.stop()
	c.flash.stop()
}

func (c *commandKey) gestures() (long, double bool) {
	return c.k.LongPress != nil, c.k.DoubleTap != nil
}
func (c *commandKey) longPress() { c.e.pressThenRefresh(c.i, c.k.LongPress, &c.w, c.refresh) }
func (c *commandKey) doubleTap() { c.e.pressThenRefresh(c.i, c.k.DoubleTap, &c.w, c.refresh) }

// mediaKey shows the last active player and its cover.
type mediaKey struct {
	e       *Engine
	i       int
	k       *config.MediaKey
	track   *panel.Track
	status  reporter
	refresh *core.Serial
	w       warner
}

func newMediaKey(e *Engine, i int, k *config.MediaKey) *mediaKey {
	m := &mediaKey{e: e, i: i, k: k}
	m.w = warner{e: e, redraw: m.draw}
	m.refresh = core.NewSerial(func(done func()) {
		e.runStatus(k.Status, func(r provider.Result) {
			m.status.result(e.log, "key "+strconv.Itoa(i)+" status", e.showStatus(k.Status), r)
			m.track = nil
			if t, ok := status.ParseTrack(r.Stdout, k.Hosts); ok {
				m.track = &t
			}
			m.draw()
			// The cover comes later; the face without it shows until then.
			if url := m.artURL(); k.Art && url != "" && e.d.Art != nil {
				if _, ok := e.d.Art.Peek(url); !ok {
					e.d.Art.Get(url, func(uri string) {
						e.post(func() {
							if uri != "" && m.artURL() == url {
								m.draw()
							}
						})
					})
				}
			}
			done()
		})
	})
	return m
}

func (m *mediaKey) artURL() string {
	if m.track == nil {
		return ""
	}
	return m.track.Art
}

func (m *mediaKey) draw() {
	cover := ""
	if url := m.artURL(); url != "" && m.e.d.Art != nil {
		cover, _ = m.e.d.Art.Peek(url)
	}
	m.e.drawFace(m.i, status.MediaFace(m.k, m.track, cover), m.w.on)
}

func (m *mediaKey) start() { m.e.follow(m.refresh, m.k.Status, m.k.Refresh) }
func (m *mediaKey) press() { m.e.pressThenRefresh(m.i, m.k.Press, &m.w, m.refresh) }
func (m *mediaKey) stop()  { m.w.stop() }

func (m *mediaKey) gestures() (long, double bool) { return m.k.LongPress != nil, m.k.DoubleTap != nil }
func (m *mediaKey) longPress()                    { m.e.pressThenRefresh(m.i, m.k.LongPress, &m.w, m.refresh) }
func (m *mediaKey) doubleTap()                    { m.e.pressThenRefresh(m.i, m.k.DoubleTap, &m.w, m.refresh) }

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
		a.e.log("key " + strconv.Itoa(a.i) + ": " + msg)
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
	e       *Engine
	i       int
	d       *config.Dial
	stdout  string
	track   *panel.Track
	trackAt time.Time
	ticker  *clock.Ticker
	status  reporter
	refresh *core.Serial
	turns   *core.Coalescer
	w       warner
}

func newDialControl(e *Engine, i int, d *config.Dial) *dialControl {
	c := &dialControl{e: e, i: i, d: d}
	c.w = warner{e: e, redraw: c.draw}
	c.refresh = core.NewSerial(func(done func()) {
		if !d.Status.IsSet() {
			done()
			return
		}
		e.runStatus(d.Status, func(r provider.Result) {
			c.status.result(e.log, "dial "+strconv.Itoa(i)+" status", e.showStatus(d.Status), r)
			c.accept(r.Stdout, true)
			done()
		})
	})
	var aim func(target float64, done func())
	if d.Headset.Role == config.HeadsetMix {
		aim = c.aim
	}
	c.turns = core.NewCoalescer(func(ticks int, done func()) {
		if d.Turn == nil {
			done()
			return
		}
		c.act(TurnArgv(d.Turn, d.Directions, d.Step, ticks), "turn", done)
	}, aim)
	return c
}

// aim turns a balance dial to a position, for the ChatMix wheel: one
// turn command, with a step of the distance from the position that the
// panel shows. A left turn moves the position up (the marker to the
// left), as the panel draws it. When the panel shows no position, the
// status runs first.
func (c *dialControl) aim(target float64, done func()) {
	from, ok := panel.ParseBalance(c.stdout)
	if !ok {
		c.refresh.Run(func() {
			if from, ok := panel.ParseBalance(c.stdout); ok {
				c.turnTo(from, target, done)
				return
			}
			c.e.log("dial " + strconv.Itoa(c.i) + ": the panel shows no position; cannot follow the ChatMix wheel")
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
	c.act(TurnArgv(c.d.Turn, c.d.Directions, math.Abs(delta), ticks), "ChatMix", done)
}

// readable tells if the panel can read an output.
func (c *dialControl) readable(stdout string) bool {
	switch c.d.Panel.Kind {
	case panel.Level:
		_, _, ok := panel.ParseLevel(stdout)
		return ok
	case panel.Balance:
		_, ok := panel.ParseBalance(stdout)
		return ok
	case panel.NowPlaying:
		_, ok := status.ParseTrack(stdout, c.d.Panel.Hosts)
		return ok
	}
	return false
}

// accept takes an output as the new state if the panel can read it, or
// always if asked to. It tells if it took it.
func (c *dialControl) accept(stdout string, always bool) bool {
	if !c.readable(stdout) && !always {
		return false
	}
	c.stdout = stdout
	if c.d.Panel.Kind == panel.NowPlaying {
		c.track = nil
		if t, ok := status.ParseTrack(stdout, c.d.Panel.Hosts); ok {
			c.track = &t
		}
		c.trackAt = c.e.d.Clock.Now()
		c.tick()
	}
	c.draw()
	return true
}

// tick moves the progress bar once a second while something plays.
func (c *dialControl) tick() {
	playing := c.track != nil && c.track.Status == "playing" && c.track.HasLength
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
func (c *dialControl) act(argv []string, what string, done func()) {
	c.e.run(argv, func(r provider.Result) {
		if r.Code != 0 {
			c.e.log(failure("dial "+strconv.Itoa(c.i)+" "+what, argv, r))
			c.w.warn()
		}
		if !c.accept(r.Stdout, false) {
			c.refresh.Run(done)
			return
		}
		if done != nil {
			done()
		}
	})
}

// press runs the press command. A dial with none does nothing.
func (c *dialControl) press() {
	if c.d.Headset.Role == config.HeadsetMic && c.e.refuseMicPress("dial "+strconv.Itoa(c.i)+" press") {
		return
	}
	if c.d.Press != nil {
		c.act(c.d.Press, "press", nil)
	}
}

func (c *dialControl) view() view.Panel {
	elapsed := 0.0
	if c.track != nil {
		// Whole milliseconds, as Date.now() gave them.
		elapsed = float64(c.e.d.Clock.Now().UnixMilli()-c.trackAt.UnixMilli()) / 1000
	}
	p := panel.View(c.d.Panel, c.stdout, c.track, elapsed)
	p.Last, p.Warn = c.i == config.DialCount-1, c.w.on
	return p
}

func (c *dialControl) draw()  { c.e.drawPanel(c.i, c.view()) }
func (c *dialControl) start() { c.e.follow(c.refresh, c.d.Status, c.d.Refresh) }

func (c *dialControl) stop() {
	c.w.stop()
	if c.ticker != nil {
		c.ticker.Stop()
		c.ticker = nil
	}
}
