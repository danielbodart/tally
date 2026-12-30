package engine

import (
	"math"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// tickEvery is the redraw period of a playing now-playing panel.
const tickEvery = time.Second

// dialControl runs a dial's commands and shows its panel.
type dialControl struct {
	e    *Engine
	deck *deck
	i    int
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
	// The cursor of a list dial: see decklist.go.
	cursor   int
	browsing bool
	idle     discardTimer
	// live tells, by value, that an item of a list is live (its status
	// in List.Live has the state "live"). nil is no live dots.
	live map[string]bool
}

func newDialControl(dk *deck, i int, name string, d *config.Dial) *dialControl {
	c := &dialControl{e: dk.e, deck: dk, i: i, name: name, d: d}
	c.w = warner{e: dk.e, redraw: c.draw}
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
		c.at = c.e.now()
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
			c.e.runPress(c.deck, title(&c.d.Panel.Label, c.name), a, vars, func(r core.Result, stopped bool) {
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
		elapsed = float64(c.e.now().UnixMilli()-c.at.UnixMilli()) / 1000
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
	if c.deck.dials[c.i] == c {
		c.deck.drawPanel(c.i, c.view())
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

func (c *dialControl) warnNow() { c.w.warn() }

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
