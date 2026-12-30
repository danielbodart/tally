package engine

import (
	"strconv"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
)

// The D-pad (config.ControlsDpad): while it shows, dial 3 steps up and
// down and its push is OK; dial 4 steps left and right and its push is
// Back. A turn to the right steps down or right.
//
// The steps follow the rule of docs/av-control.md "Navigation steps":
// they go to the device no faster than the rate of the D-pad. Faster
// steps wait in a queue. When the dial stops (no tick for dpadStop),
// or turns the other way, or another dial turns, every step that waits
// drops, so the menu stops when the hand stops. The log tells each step
// that goes (see runPress) and each drop, to measure the rate.

// dpadStop is the time with no tick after which the dial counts as
// stopped.
const dpadStop = 250 * time.Millisecond

// dpadState is the queue of the steps of the D-pad.
type dpadState struct {
	// dial and dir are the dial and the direction of the steps that
	// wait; left is their number.
	dial, dir, left int
	// next is the time when the next step may go.
	next        time.Time
	pump, stop  clock.Timer
	gen, stopGn int
}

// shownDpad gives the D-pad that shows, or nil.
func (e *Engine) shownDpad() *config.Dpad {
	if e.mode != nil {
		return nil
	}
	c := e.shownControls()
	if c == nil || c.Kind != config.ControlsDpad {
		return nil
	}
	return c.Dpad
}

// dpadTitle names the D-pad in the log and on the strip.
func (e *Engine) dpadTitle() string {
	return e.cfg.Strip.Sources[e.ctl.src].Label + " D-pad"
}

// dpadTurn takes a turn of dial i while the D-pad shows. It is false
// for a dial that is not one of the D-pad.
func (e *Engine) dpadTurn(i, ticks int) bool {
	d := e.shownDpad()
	if d == nil || (i != config.DpadUpDown && i != config.DpadLeftRight) || ticks == 0 {
		return false
	}
	st := &e.dpad
	dir := 1
	if ticks < 0 {
		dir, ticks = -1, -ticks
	}
	if st.dial != i || st.dir != dir {
		e.dropSteps()
		st.dial, st.dir = i, dir
	}
	st.left += ticks
	st.stopGn++
	g := st.stopGn
	if st.stop != nil {
		st.stop.Stop()
	}
	st.stop = e.after(dpadStop, func() {
		if g == st.stopGn {
			e.dropSteps()
		}
	})
	e.pumpSteps()
	return true
}

// dpadPress takes a push of dial i while the D-pad shows: OK or Back.
func (e *Engine) dpadPress(i int) bool {
	d := e.shownDpad()
	if d == nil || (i != config.DpadUpDown && i != config.DpadLeftRight) {
		return false
	}
	e.dropSteps()
	a := d.OK
	if i == config.DpadLeftRight {
		a = d.Back
	}
	e.runStep(*a)
	return true
}

// pumpSteps sends the next step if the rate lets it, and sets a timer
// for the step after it.
func (e *Engine) pumpSteps() {
	st := &e.dpad
	d := e.shownDpad()
	if d == nil || st.left == 0 {
		return
	}
	now := e.d.Clock.Now()
	if wait := st.next.Sub(now); wait > 0 {
		if st.pump == nil {
			g := st.gen
			st.pump = e.after(wait, func() {
				if g == st.gen {
					st.pump = nil
					e.pumpSteps()
				}
			})
		}
		return
	}
	a := d.Down
	switch {
	case st.dial == config.DpadUpDown && st.dir < 0:
		a = d.Up
	case st.dial == config.DpadLeftRight && st.dir < 0:
		a = d.Left
	case st.dial == config.DpadLeftRight:
		a = d.Right
	}
	st.left--
	st.next = now.Add(time.Duration(float64(time.Second) / d.Rate))
	e.runStep(*a)
	if st.left > 0 {
		e.pumpSteps()
	}
}

// runStep runs one step of the D-pad, as a press: the log tells it.
func (e *Engine) runStep(a core.ActionRef) {
	title := e.dpadTitle()
	e.runPress(title, a, nil, func(r core.Result) {
		if r.Failed() {
			e.logFailures(title, r)
		}
	})
}

// dropSteps drops the steps that wait, and logs how many.
func (e *Engine) dropSteps() {
	st := &e.dpad
	if st.left > 0 && e.cfg.Strip != nil && e.ctl.src >= 0 {
		e.log(e.dpadTitle() + ": dropped " + strconv.Itoa(st.left) + " step(s) at the stop of the dial")
	}
	st.left = 0
	st.gen++
	if st.pump != nil {
		st.pump.Stop()
		st.pump = nil
	}
}

// stopDpad drops the steps and stops the timers of the D-pad.
func (e *Engine) stopDpad() {
	e.dropSteps()
	st := &e.dpad
	st.stopGn++
	if st.stop != nil {
		st.stop.Stop()
		st.stop = nil
	}
	st.dial, st.dir = 0, 0
}
