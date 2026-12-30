package engine

import (
	"strconv"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
)

// The navigation (config.ControlsNavigation): while it shows, dial 3
// steps up and down and its push is OK; dial 4 steps left and right and
// its push is Back. A turn to the right steps up or right, as a turn to
// the right turns a level up.
//
// The steps follow the rule of docs/av-control.md "Navigation steps":
// they go to the device no faster than the rate of the navigation. Faster
// steps wait in a queue. When the dial stops (no tick for navStop),
// or turns the other way, or another dial turns, every step that waits
// drops, so the menu stops when the hand stops. The log tells each step
// that goes (see runPress) and each drop, to measure the rate.

// navStop is the time with no tick after which the dial counts as
// stopped.
const navStop = 250 * time.Millisecond

// navState is the queue of the steps of the navigation.
type navState struct {
	// dial and dir are the dial and the direction of the steps that
	// wait; left is their number.
	dial, dir, left int
	// next is the time when the next step may go.
	next        time.Time
	pump, stop  clock.Timer
	gen, stopGn int
}

// shownNav gives the navigation that shows, or nil.
func (e *Engine) shownNav() *config.Navigation {
	if e.mode != nil {
		return nil
	}
	c := e.shownControls()
	if c == nil || c.Kind != config.ControlsNavigation {
		return nil
	}
	return c.Navigation
}

// navTitle names the navigation in the log.
func (e *Engine) navTitle() string {
	return e.cfg.Strip.Sources[e.ctl.src].Label + " navigation"
}

// navTurn takes a turn of dial i while the navigation shows. It is
// false for a dial that is not one of the navigation.
func (e *Engine) navTurn(i, ticks int) bool {
	d := e.shownNav()
	if d == nil || (i != config.NavUpDown && i != config.NavLeftRight) || ticks == 0 {
		return false
	}
	st := &e.nav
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
	st.stop = e.after(navStop, func() {
		if g == st.stopGn {
			e.dropSteps()
		}
	})
	e.pumpSteps()
	return true
}

// navPress takes a push of dial i while the navigation shows: OK or
// Back.
func (e *Engine) navPress(i int) bool {
	d := e.shownNav()
	if d == nil || (i != config.NavUpDown && i != config.NavLeftRight) {
		return false
	}
	e.dropSteps()
	a := d.OK
	if i == config.NavLeftRight {
		a = d.Back
	}
	e.runStep(*a)
	return true
}

// pumpSteps sends the next step if the rate lets it, and sets a timer
// for the step after it.
func (e *Engine) pumpSteps() {
	st := &e.nav
	d := e.shownNav()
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
	a := d.Up
	switch {
	case st.dial == config.NavUpDown && st.dir < 0:
		a = d.Down
	case st.dial == config.NavLeftRight && st.dir < 0:
		a = d.Left
	case st.dial == config.NavLeftRight:
		a = d.Right
	}
	st.left--
	st.next = now.Add(time.Duration(float64(time.Second) / d.Rate))
	e.runStep(*a)
	if st.left > 0 {
		e.pumpSteps()
	}
}

// runStep runs one step of the navigation, as a press: the log tells
// it.
func (e *Engine) runStep(a core.ActionRef) {
	title := e.navTitle()
	e.runPress(title, a, nil, func(r core.Result, stopped bool) {
		if r.Failed() && !stopped {
			e.logFailures(title, r)
		}
	})
}

// dropSteps drops the steps that wait, and logs how many.
func (e *Engine) dropSteps() {
	st := &e.nav
	if st.left > 0 && e.cfg.Strip != nil && e.ctl.src >= 0 {
		e.log(e.navTitle() + ": dropped " + strconv.Itoa(st.left) + " step(s) at the stop of the dial")
	}
	st.left = 0
	st.gen++
	if st.pump != nil {
		st.pump.Stop()
		st.pump = nil
	}
}

// stopNav drops the steps and stops the timers of the navigation.
func (e *Engine) stopNav() {
	e.dropSteps()
	st := &e.nav
	st.stopGn++
	if st.stop != nil {
		st.stop.Stop()
		st.stop = nil
	}
	st.dial, st.dir = 0, 0
}
