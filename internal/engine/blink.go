package engine

import (
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The blink: a key whose state has "blink" swaps between the tone of its
// state and the idle tone. The icon and the words stay. All blinking
// keys share one clock, so they blink together: a key that starts to
// blink joins the phase that shows. The phase shows for the theme's
// blink.on, then the idle tone for blink.off. A change of phase sends
// only the blinking keys again.
//
// The clock runs only while a key blinks. It stops while the deck
// sleeps, and while the configuration mode shows the test pattern. In
// the configuration mode, the rate is the rate that the deck shows, so
// a change of it shows at once.

// blinker is the shared clock of the blinking keys.
type blinker struct {
	timer clock.Timer
	// off tells that the blinking keys show the idle tone.
	off bool
	gen int
	// rate is the rate of the phase that the timer ends.
	rate theme.BlinkLayout
}

// blinks tells if a key view blinks. The failure face does not.
func blinks(k view.Key) bool {
	return k.Kind == view.KeyFace && k.Face.Blink && !k.Face.Warn
}

// blinkTone gives a key view in the phase of the blink.
func (e *Engine) blinkTone(k view.Key) view.Key {
	if e.blink.off && blinks(k) {
		k.Face.Tone = "idle"
	}
	return k
}

// blinkRate is the rate of the look that shows.
func (e *Engine) blinkRate() theme.BlinkLayout {
	if e.mode != nil {
		l, _ := e.mode.shown()
		return l.Theme.Blink
	}
	return e.look.Theme.Blink
}

// shouldBlink tells if the clock must run.
func (e *Engine) shouldBlink() bool {
	if e.sleep.asleep {
		return false
	}
	if e.mode != nil {
		if _, pattern := e.mode.shown(); pattern {
			return false
		}
	}
	for _, k := range e.keyViews {
		if blinks(k) {
			return true
		}
	}
	return false
}

// syncBlink starts the clock when a key blinks, and stops it when none
// does. A key view that changes calls it.
func (e *Engine) syncBlink() {
	run := e.shouldBlink()
	switch {
	case run && e.blink.timer == nil:
		e.blink.off = false
		e.scheduleBlink()
	case !run && e.blink.timer != nil:
		e.stopBlink()
	case run && e.blinkRate() != e.blink.rate:
		// The configuration mode changed the rate: the phase that shows
		// starts again with the new time.
		e.scheduleBlink()
	}
}

// stopBlink stops the clock. The blinking keys show their state again.
func (e *Engine) stopBlink() {
	e.blink.gen++
	if e.blink.timer != nil {
		e.blink.timer.Stop()
		e.blink.timer = nil
	}
	if e.blink.off {
		e.blink.off = false
		e.showBlinking()
	}
}

// scheduleBlink sets the clock for the end of the phase that shows.
func (e *Engine) scheduleBlink() {
	if e.blink.timer != nil {
		e.blink.timer.Stop()
	}
	e.blink.gen++
	g := e.blink.gen
	r := e.blinkRate()
	e.blink.rate = r
	d := r.On
	if e.blink.off {
		d = r.Off
	}
	e.blink.timer = e.after(time.Duration(d*float64(time.Millisecond)), func() {
		if g != e.blink.gen {
			return
		}
		e.blink.off = !e.blink.off
		e.showBlinking()
		if g == e.blink.gen {
			e.scheduleBlink()
		}
	})
}

// showBlinking sends the blinking keys again, in the phase that shows.
func (e *Engine) showBlinking() {
	for i, k := range e.keyViews {
		if blinks(k) {
			e.showKey(i)
		}
	}
}
