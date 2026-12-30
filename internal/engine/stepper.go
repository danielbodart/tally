package engine

import (
	"strconv"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
)

// The steps of a navigation follow the rule of docs/av-control.md
// "Navigation steps": they go to the device no faster than the rate of
// the navigation. Faster steps wait in a queue. When the steps stop
// coming (none for stepStop), or go another way, or OK or Back comes,
// every step that waits drops, so the menu stops when the hand stops.
// The log tells each step that goes (see runPress) and each drop, to
// measure the rate.

// stepStop is the time with no new step after which the hand counts as
// stopped.
const stepStop = 250 * time.Millisecond

// direction is the way of a step.
type direction int

const (
	stepUp direction = iota + 1
	stepDown
	stepLeft
	stepRight
)

// stepper is the queue of the navigation steps of one surface.
type stepper struct {
	e *Engine
	// run runs the action of a step, as a press of the surface.
	run func(title string, a core.ActionRef)
	// keep tells that steps wait until they go or the surface drops them:
	// each press of a key counts. Without it, they drop after stepStop.
	keep bool
	// nav and dir are the navigation and the direction of the steps that
	// wait; left is their number. title names them in the log.
	nav   *config.Navigation
	dir   direction
	left  int
	title string
	// next is the time when the next step may go.
	next         time.Time
	pump, idle   clock.Timer
	gen, idleGen int
}

// add adds n steps in a direction. Steps in another direction that wait
// drop.
func (s *stepper) add(nav *config.Navigation, title string, dir direction, n int) {
	if s.nav != nav || s.dir != dir {
		s.drop()
		s.nav, s.dir, s.title = nav, dir, title
	}
	s.left += n
	if s.keep {
		s.send()
		return
	}
	s.idleGen++
	g := s.idleGen
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idle = s.e.after(stepStop, func() {
		if g == s.idleGen {
			s.drop()
		}
	})
	s.send()
}

// press runs OK or Back at once: the steps that wait drop.
func (s *stepper) press(title string, a core.ActionRef) {
	s.drop()
	s.run(title, a)
}

// send sends each step that the rate lets go now, and sets a timer for
// the step after it.
func (s *stepper) send() {
	for s.left > 0 {
		now := s.e.now()
		if wait := s.next.Sub(now); wait > 0 {
			if s.pump == nil {
				g := s.gen
				s.pump = s.e.after(wait, func() {
					if g == s.gen {
						s.pump = nil
						s.send()
					}
				})
			}
			return
		}
		s.left--
		s.next = now.Add(time.Duration(float64(time.Second) / s.nav.Rate))
		s.run(s.title, *s.action())
	}
}

// action gives the action of a step in the direction of the queue.
func (s *stepper) action() config.Action {
	switch s.dir {
	case stepUp:
		return s.nav.Up
	case stepDown:
		return s.nav.Down
	case stepLeft:
		return s.nav.Left
	}
	return s.nav.Right
}

// drop drops the steps that wait, and logs how many.
func (s *stepper) drop() {
	if s.left > 0 {
		s.e.log(s.title + ": dropped " + strconv.Itoa(s.left) + " step(s) at the stop of the dial")
	}
	s.left = 0
	s.gen++
	if s.pump != nil {
		s.pump.Stop()
		s.pump = nil
	}
}

// stop drops the steps and stops the timers.
func (s *stepper) stop() {
	s.drop()
	s.idleGen++
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	s.nav, s.dir = nil, 0
}
