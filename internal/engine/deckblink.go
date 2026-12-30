package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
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
func (d *deck) blinkTone(k view.Key) view.Key {
	if d.blink.off && blinks(k) {
		k.Face.Tone = "idle"
	}
	return k
}

// blinkRate is the rate of the look that shows.
func (d *deck) blinkRate() theme.BlinkLayout {
	if d.mode != nil {
		l, _ := d.mode.shown()
		return l.Theme.Blink
	}
	return d.e.look.Theme.Blink
}

// shouldBlink tells if the clock must run.
func (d *deck) shouldBlink() bool {
	if d.sleep.asleep {
		return false
	}
	if d.mode != nil {
		if _, pattern := d.mode.shown(); pattern {
			return false
		}
	}
	for _, k := range d.keyViews {
		if blinks(k) {
			return true
		}
	}
	return false
}

// syncBlink starts the clock when a key blinks, and stops it when none
// does. A key view that changes calls it.
func (d *deck) syncBlink() {
	run := d.shouldBlink()
	switch {
	case run && d.blink.timer == nil:
		d.blink.off = false
		d.scheduleBlink()
	case !run && d.blink.timer != nil:
		d.stopBlink()
	case run && d.blinkRate() != d.blink.rate:
		// The configuration mode changed the rate: the phase that shows
		// starts again with the new time.
		d.scheduleBlink()
	}
}

// stopBlink stops the clock. The blinking keys show their state again.
func (d *deck) stopBlink() {
	d.blink.gen++
	if d.blink.timer != nil {
		d.blink.timer.Stop()
		d.blink.timer = nil
	}
	if d.blink.off {
		d.blink.off = false
		d.showBlinking()
	}
}

// scheduleBlink sets the clock for the end of the phase that shows.
func (d *deck) scheduleBlink() {
	if d.blink.timer != nil {
		d.blink.timer.Stop()
	}
	d.blink.gen++
	g := d.blink.gen
	r := d.blinkRate()
	d.blink.rate = r
	wait := r.On
	if d.blink.off {
		wait = r.Off
	}
	d.blink.timer = d.e.after(time.Duration(wait*float64(time.Millisecond)), func() {
		if g != d.blink.gen {
			return
		}
		d.blink.off = !d.blink.off
		d.showBlinking()
		if g == d.blink.gen {
			d.scheduleBlink()
		}
	})
}

// showBlinking sends the blinking keys again, in the phase that shows.
func (d *deck) showBlinking() {
	for i, k := range d.keyViews {
		if blinks(k) {
			d.showKey(i)
		}
	}
}
