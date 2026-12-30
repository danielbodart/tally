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
func (d *deck) shownNav() *config.Navigation {
	if d.mode != nil {
		return nil
	}
	c := d.shownControls()
	if c == nil || c.Kind != config.ControlsNavigation {
		return nil
	}
	return c.Navigation
}

// navTitle names the navigation in the log.
func (d *deck) navTitle() string {
	return d.e.cfg.Strip.Sources[d.ctl.src].Label + " navigation"
}

// navTurn takes a turn of dial i while the navigation shows. It is
// false for a dial that is not one of the navigation.
func (d *deck) navTurn(i, ticks int) bool {
	nav := d.shownNav()
	if nav == nil || (i != config.NavUpDown && i != config.NavLeftRight) || ticks == 0 {
		return false
	}
	st := &d.nav
	dir := 1
	if ticks < 0 {
		dir, ticks = -1, -ticks
	}
	if st.dial != i || st.dir != dir {
		d.dropSteps()
		st.dial, st.dir = i, dir
	}
	st.left += ticks
	st.stopGn++
	g := st.stopGn
	if st.stop != nil {
		st.stop.Stop()
	}
	st.stop = d.e.after(navStop, func() {
		if g == st.stopGn {
			d.dropSteps()
		}
	})
	d.pumpSteps()
	return true
}

// navPress takes a push of dial i while the navigation shows: OK or
// Back.
func (d *deck) navPress(i int) bool {
	nav := d.shownNav()
	if nav == nil || (i != config.NavUpDown && i != config.NavLeftRight) {
		return false
	}
	d.dropSteps()
	a := nav.OK
	if i == config.NavLeftRight {
		a = nav.Back
	}
	d.runStep(*a)
	return true
}

// pumpSteps sends the next step if the rate lets it, and sets a timer
// for the step after it.
func (d *deck) pumpSteps() {
	st := &d.nav
	nav := d.shownNav()
	if nav == nil || st.left == 0 {
		return
	}
	now := d.e.now()
	if wait := st.next.Sub(now); wait > 0 {
		if st.pump == nil {
			g := st.gen
			st.pump = d.e.after(wait, func() {
				if g == st.gen {
					st.pump = nil
					d.pumpSteps()
				}
			})
		}
		return
	}
	a := nav.Up
	switch {
	case st.dial == config.NavUpDown && st.dir < 0:
		a = nav.Down
	case st.dial == config.NavLeftRight && st.dir < 0:
		a = nav.Left
	case st.dial == config.NavLeftRight:
		a = nav.Right
	}
	st.left--
	st.next = now.Add(time.Duration(float64(time.Second) / nav.Rate))
	d.runStep(*a)
	if st.left > 0 {
		d.pumpSteps()
	}
}

// runStep runs one step of the navigation, as a press: the log tells
// it.
func (d *deck) runStep(a core.ActionRef) {
	title := d.navTitle()
	d.runPress(title, a, nil, func(r core.Result, stopped bool) {
		if r.Failed() && !stopped {
			d.e.logFailures(title, r)
		}
	})
}

// dropSteps drops the steps that wait, and logs how many.
func (d *deck) dropSteps() {
	st := &d.nav
	if st.left > 0 && d.e.cfg.Strip != nil && d.ctl.src >= 0 {
		d.e.log(d.navTitle() + ": dropped " + strconv.Itoa(st.left) + " step(s) at the stop of the dial")
	}
	st.left = 0
	st.gen++
	if st.pump != nil {
		st.pump.Stop()
		st.pump = nil
	}
}

// stopNav drops the steps and stops the timers of the navigation.
func (d *deck) stopNav() {
	d.dropSteps()
	st := &d.nav
	st.stopGn++
	if st.stop != nil {
		st.stop.Stop()
		st.stop = nil
	}
	st.dial, st.dir = 0, 0
}
