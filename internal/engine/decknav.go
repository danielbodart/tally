package engine

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
)

// The navigation (config.ControlsNavigation): while it shows, dial 3
// steps up and down and its push is OK; dial 4 steps left and right and
// its push is Back. A turn to the right steps up or right, as a turn to
// the right turns a level up. The steps go through a stepper.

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
	return d.e.cfg.Strip.Sources[d.e.live.src].Label + " navigation"
}

// navTurn takes a turn of dial i while the navigation shows. It is
// false for a dial that is not one of the navigation.
func (d *deck) navTurn(i, ticks int) bool {
	nav := d.shownNav()
	if nav == nil || (i != config.NavUpDown && i != config.NavLeftRight) || ticks == 0 {
		return false
	}
	right, left := stepUp, stepDown
	if i == config.NavLeftRight {
		right, left = stepRight, stepLeft
	}
	if ticks < 0 {
		right, ticks = left, -ticks
	}
	d.nav.add(nav, d.navTitle(), right, ticks)
	return true
}

// navPress takes a push of dial i while the navigation shows: OK or
// Back.
func (d *deck) navPress(i int) bool {
	nav := d.shownNav()
	if nav == nil || (i != config.NavUpDown && i != config.NavLeftRight) {
		return false
	}
	a := nav.OK
	if i == config.NavLeftRight {
		a = nav.Back
	}
	d.nav.press(d.navTitle(), *a)
	return true
}

// runStep runs one step of the navigation, as a press: the log tells
// it.
func (d *deck) runStep(title string, a core.ActionRef) {
	d.e.runPress(d, title, a, nil, func(r core.Result, stopped bool) {
		if r.Failed() && !stopped {
			d.e.logFailures(title, r)
		}
	})
}
