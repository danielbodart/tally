package engine

import (
	"strconv"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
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

func (e *Engine) drawFace(i int, f view.Face, warn bool) {
	f.Warn = warn
	e.d.Surface.DrawKey(i, view.Key{Kind: view.KeyFace, Face: f, Area: e.cfg.KeyArea})
}

// pressThenRefresh runs a key's press command, if any, warns if it
// fails, and then always runs the status again.
func (e *Engine) pressThenRefresh(i int, press config.Argv, w *warner, refresh *serial) {
	if press == nil {
		refresh.run(nil)
		return
	}
	e.run(press, func(r provider.Result) {
		if r.Code != 0 {
			e.log(failure("key "+itoa(i)+" press", press, r))
			w.warn()
		}
		refresh.run(nil)
	})
}

func itoa(i int) string { return strconv.Itoa(i) }

// commandKey shows the state its status command prints.
type commandKey struct {
	e       *Engine
	i       int
	k       *config.CommandKey
	stdout  string
	status  reporter
	refresh *serial
	w       warner
}

func newCommandKey(e *Engine, i int, k *config.CommandKey) *commandKey {
	c := &commandKey{e: e, i: i, k: k}
	c.w = warner{e: e, redraw: c.draw}
	c.refresh = newSerial(func(done func()) {
		if !k.Status.IsSet() {
			done()
			return
		}
		e.runStatus(k.Status, func(r provider.Result) {
			if r.Code != 0 {
				c.status.report(e.log, "key "+itoa(i)+" status", e.showStatus(k.Status), r)
			} else {
				c.status.ok()
			}
			// Also on a failure: empty output shows the default state.
			c.stdout = r.Stdout
			c.draw()
			done()
		})
	})
	return c
}

func (c *commandKey) draw() {
	c.e.drawFace(c.i, status.SelectFace(c.k.Face, c.k.States, c.stdout), c.w.on)
}

func (c *commandKey) press() { c.e.pressThenRefresh(c.i, c.k.Press, &c.w, c.refresh) }
func (c *commandKey) stop()  { c.w.stop() }

// mediaKey shows the last active player and its cover.
type mediaKey struct {
	e       *Engine
	i       int
	k       *config.MediaKey
	track   *status.Track
	status  reporter
	refresh *serial
	w       warner
}

func newMediaKey(e *Engine, i int, k *config.MediaKey) *mediaKey {
	m := &mediaKey{e: e, i: i, k: k}
	m.w = warner{e: e, redraw: m.draw}
	m.refresh = newSerial(func(done func()) {
		e.runStatus(k.Status, func(r provider.Result) {
			if r.Code != 0 {
				m.status.report(e.log, "key "+itoa(i)+" status", e.showStatus(k.Status), r)
			} else {
				m.status.ok()
			}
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

func (m *mediaKey) press() { m.e.pressThenRefresh(m.i, m.k.Press, &m.w, m.refresh) }
func (m *mediaKey) stop()  { m.w.stop() }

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
		for s := range states {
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
		a.e.log("key " + itoa(a.i) + ": " + msg)
		a.w.warn()
	}
	if a.fade == nil {
		failed("atem " + a.k.Host + " is offline")
		return
	}
	f, ctx := a.fade, a.e.ctx
	a.e.spawn(func() func() {
		if err := f.Toggle(ctx); err != nil {
			return func() { failed(err.Error()) }
		}
		return nil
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
	track   *status.Track
	trackAt time.Time
	ticker  *repeat
	status  reporter
	refresh *serial
	turns   *coalescer
	w       warner
}

func newDialControl(e *Engine, i int, d *config.Dial) *dialControl {
	c := &dialControl{e: e, i: i, d: d}
	c.w = warner{e: e, redraw: c.draw}
	c.refresh = newSerial(func(done func()) {
		if !d.Status.IsSet() {
			done()
			return
		}
		e.runStatus(d.Status, func(r provider.Result) {
			if r.Code != 0 {
				c.status.report(e.log, "dial "+itoa(i)+" status", e.showStatus(d.Status), r)
			} else {
				c.status.ok()
			}
			c.accept(r.Stdout, true)
			done()
		})
	})
	c.turns = newCoalescer(func(ticks int, done func()) {
		if d.Turn == nil {
			done()
			return
		}
		c.act(TurnArgv(d.Turn, d.Directions, d.Step, ticks), "turn", done)
	})
	return c
}

// readable tells if the panel can read an output.
func (c *dialControl) readable(stdout string) bool {
	switch c.d.Panel.Kind {
	case config.PanelLevel:
		_, _, ok := status.ParseLevel(stdout)
		return ok
	case config.PanelBalance:
		_, ok := status.ParseBalance(stdout)
		return ok
	case config.PanelNowPlaying:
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
	if c.d.Panel.Kind == config.PanelNowPlaying {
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
		var r *repeat
		r = every(c.e.d.Clock, tickEvery, func() {
			c.e.post(func() {
				if c.ticker == r {
					c.draw()
				}
			})
		})
		c.ticker = r
	}
	if !playing && c.ticker != nil {
		c.ticker.stop()
		c.ticker = nil
	}
}

// act runs a press or turn command. The helpers print the new state; if
// this one did not, the status runs. The output counts even after a
// failure, if the panel can read it.
func (c *dialControl) act(argv []string, what string, done func()) {
	c.e.run(argv, func(r provider.Result) {
		if r.Code != 0 {
			c.e.log(failure("dial "+itoa(c.i)+" "+what, argv, r))
			c.w.warn()
		}
		if !c.accept(r.Stdout, false) {
			c.refresh.run(done)
			return
		}
		if done != nil {
			done()
		}
	})
}

// press runs the press command. A dial with none does nothing.
func (c *dialControl) press() {
	if c.d.Press != nil {
		c.act(c.d.Press, "press", nil)
	}
}

func (c *dialControl) view() view.Panel {
	p := view.Panel{Last: c.i == config.DialCount-1, Warn: c.w.on}
	cp := c.d.Panel
	switch cp.Kind {
	case config.PanelBlank:
		p.Kind = view.PanelBlank
	case config.PanelLevel:
		v, muted, ok := status.ParseLevel(c.stdout)
		p.Kind = view.PanelLevel
		p.Level = view.Level{Label: cp.Label, Value: v, HasValue: ok, Muted: muted, Badge: cp.Badge, Color: cp.Color}
	case config.PanelBalance:
		pos, ok := status.ParseBalance(c.stdout)
		p.Kind = view.PanelBalance
		p.Balance = view.Balance{Left: cp.Left, Right: cp.Right, Position: pos, HasPosition: ok,
			LeftColor: cp.LeftColor, RightColor: cp.RightColor}
	case config.PanelNowPlaying:
		p.Kind = view.PanelNowPlaying
		if t := c.track; t != nil {
			p.NowPlaying.HasTrack = true
			p.NowPlaying.Track = view.Track{Status: t.Status, Source: t.Source, Title: t.Title, Artist: t.Artist}
			if t.HasLength && t.HasPosition {
				elapsed := 0.0
				if t.Status == "playing" {
					// Whole milliseconds, as Date.now() gave them.
					elapsed = float64(c.e.d.Clock.Now().UnixMilli()-c.trackAt.UnixMilli()) / 1000
				}
				p.NowPlaying.Track.Progress = min(1, (t.Position+elapsed)/t.Length)
				p.NowPlaying.Track.HasProgress = true
			}
		}
	}
	return p
}

func (c *dialControl) draw() { c.e.d.Surface.DrawPanel(c.i, c.view()) }

func (c *dialControl) stop() {
	c.w.stop()
	if c.ticker != nil {
		c.ticker.stop()
		c.ticker = nil
	}
}
