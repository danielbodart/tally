package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/look/view"
)

// The key gestures: a long press and a double tap, per key, opt in.
//
// A key with neither acts at once on key down, as before.
//
// A key with a long press acts its tap on the release, if the release
// comes before the theme's long press time. At that time, the long
// press acts while the key is still down, and the release then does
// nothing. From the theme's holdFrom time, a ring traces the edge of the
// key: it is full at the long press. Before holdFrom, nothing shows, so a
// tap does not flicker.
//
// A key with a double tap waits the theme's double-tap time after the
// release of a tap. A second push in that time is the double tap: it
// acts on its key down, and its release does nothing. Else the tap acts
// when the time ends.
//
// A push that the sleep swallows (a wake) does not start a gesture. When
// the deck goes to sleep, the configuration mode begins, or the deck is
// gone, the gestures stop: a hold ends without its action, a tap that
// waits is dropped, and the release of a key that is still down does
// nothing (it does not wake the deck).

// frameEvery is the time between two frames of the ring.
const frameEvery = 40 * time.Millisecond

// gestured is a key control with gestures. A key control that is not one
// has none.
type gestured interface {
	// gestures tells which gestures the key has now.
	gestures() (long, double bool)
	longPress()
	doubleTap()
}

// keyGesture is the state of the gestures of one key.
type keyGesture struct {
	// down tells that the gestures follow a push of the key.
	down bool
	// double tells that the push can be the first of a double tap.
	double bool
	// done tells that the push acted already: a long press that fired,
	// or the second tap of a double tap. Its release does nothing.
	done bool
	// orphan tells that the gestures stopped while the key was down: its
	// release does nothing and does not wake the deck.
	orphan bool
	// at is the time of the key down.
	at time.Time
	// hold is the progress of the ring that shows, 0 to 1; 0 is none.
	hold float64
	// timer is the next step of a hold: the start of the ring, a frame,
	// or the long press. gen drops a step of an old push.
	timer clock.Timer
	gen   int
	// waiting tells that a tap waits for a second tap, until tapTimer.
	waiting  bool
	tapTimer clock.Timer
	tapGen   int
}

// gestureMs gives a time of the theme's gestures.
func (d *deck) gestureMs(v float64) time.Duration {
	return time.Duration(v * float64(time.Millisecond))
}

// keyInput is a push or a release of a key, outside the configuration
// mode.
func (d *deck) keyInput(i int, down bool) {
	c := d.keys[i]
	if c == nil {
		return
	}
	var long, double bool
	gc, ok := c.(gestured)
	if ok {
		long, double = gc.gestures()
	}
	st := &d.gest[i]
	if down {
		st.orphan = false
		if st.waiting {
			// The second tap.
			d.stopWait(i)
			st.down, st.double, st.done = true, false, true
			gc.doubleTap()
			return
		}
		if !long && !double {
			st.down = false
			c.press()
			return
		}
		d.stopHold(i)
		st.down, st.double, st.done, st.at = true, double, false, d.e.now()
		if long {
			d.holdStep(i, st.gen)
		}
		return
	}
	if !st.down {
		return
	}
	st.down = false
	d.stopHold(i)
	if st.done {
		st.done = false
		return
	}
	if st.double {
		st.waiting = true
		st.tapGen++
		g := st.tapGen
		st.tapTimer = d.e.after(d.gestureMs(d.e.look.Theme.Gestures.DoubleTap), func() {
			if g != st.tapGen || !st.waiting {
				return
			}
			st.waiting, st.tapTimer = false, nil
			c.press()
		})
		return
	}
	c.press()
}

// holdStep sets the timer for the next step of a hold: the start of the
// ring at holdFrom, a frame of the ring, or the long press.
func (d *deck) holdStep(i, gen int) {
	st := &d.gest[i]
	g := d.e.look.Theme.Gestures
	from, long := d.gestureMs(g.HoldFrom), d.gestureMs(g.LongPress)
	held := d.e.now().Sub(st.at)
	var wait time.Duration
	switch {
	case held < from:
		wait = from - held
	default:
		wait = min(frameEvery, long-held)
	}
	st.timer = d.e.after(wait, func() {
		if gen != st.gen || !st.down {
			return
		}
		st.timer = nil
		held := d.e.now().Sub(st.at)
		if held >= long {
			d.firePress(i)
			return
		}
		p := float64(held-from) / float64(long-from)
		// The ring shows from holdFrom: at 0 it is the faint ring and
		// the start of the line.
		d.setHold(i, max(p, 0.001))
		d.holdStep(i, gen)
	})
}

// firePress acts the long press of a key that is still down. The ring
// stays full until the release.
func (d *deck) firePress(i int) {
	st := &d.gest[i]
	st.done = true
	d.setHold(i, 1)
	if gc, ok := d.keys[i].(gestured); ok {
		gc.longPress()
	}
}

// setHold shows the ring of a key at a progress.
func (d *deck) setHold(i int, p float64) {
	st := &d.gest[i]
	if st.hold == p {
		return
	}
	st.hold = p
	if d.keys[i] != nil {
		d.keys[i].draw()
	}
}

// holdOf gives the progress of the ring of a key, 0 for none.
func (d *deck) holdOf(i int) float64 { return d.gest[i].hold }

// stopHold stops the hold of a key and takes its ring away.
func (d *deck) stopHold(i int) {
	st := &d.gest[i]
	st.gen++
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	d.setHold(i, 0)
}

// stopWait drops the tap that waits for a second tap.
func (d *deck) stopWait(i int) {
	st := &d.gest[i]
	st.tapGen++
	st.waiting = false
	if st.tapTimer != nil {
		st.tapTimer.Stop()
		st.tapTimer = nil
	}
}

// stopGestures stops the gestures of every key. With orphan, the release
// of a key that is down does nothing when it comes.
func (d *deck) stopGestures(orphan bool) {
	for i := range d.gest {
		st := &d.gest[i]
		if st.down && orphan {
			st.orphan = true
		}
		st.down, st.done = false, false
		d.stopHold(i)
		d.stopWait(i)
	}
}

// orphanRelease tells if a key event is the release of a push that the
// gestures stopped: it must do nothing, not even wake the deck. Any
// event of the key takes the mark away.
func (d *deck) orphanRelease(i int, down bool) bool {
	if i < 0 || i >= config.KeyCount || !d.gest[i].orphan {
		return false
	}
	d.gest[i].orphan = false
	return !down
}

// withHold puts the ring of a key on its view.
func (d *deck) withHold(i int, k view.Key) view.Key {
	if h := d.gest[i].hold; h > 0 && k.Kind == view.KeyFace {
		k.Face.Hold = h
	}
	return k
}
