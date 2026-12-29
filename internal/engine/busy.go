package engine

import (
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/view"
)

// The waiting ring: a ring that laps round the edge of a key while
// tally waits, for a slow command or for a state that is busy, such as
// a camera that starts. It is the drawing of the hold ring, with no
// power mark and no words. It laps once in busyLap, and starts again at
// the top after each lap.
//
// A command shows the ring only when it still runs busyFrom after its
// start, so a fast command does not flicker. A hold or a fade on the
// key wins over the ring.

const (
	// busyFrom is the time after which a command that still runs shows
	// the ring.
	busyFrom = 200 * time.Millisecond
	// busyLap is the time of one lap.
	busyLap = time.Second
)

// keyBusy is the waiting ring of one key.
type keyBusy struct {
	// n counts the waits that run. The ring shows from the time from,
	// while n > 0.
	n     int
	from  time.Time
	timer clock.Timer
	gen   int
	// ticks stops the frames of an earlier start of the ring.
	ticks int
}

// beginBusy starts a wait on a key: after delay, the ring shows. It
// does not draw: the ring comes with the next draw or tick. With more
// waits, the ring shows from the first of their times. The end function
// stops this wait; it does nothing after a second call, or after
// stopBusy.
func (e *Engine) beginBusy(i int, delay time.Duration) (end func()) {
	b := &e.waits[i]
	b.n++
	if from := e.d.Clock.Now().Add(delay); b.n == 1 || from.Before(b.from) {
		b.from = from
		if b.timer != nil {
			b.timer.Stop()
		}
		b.ticks++
		g, t := b.gen, b.ticks
		var tick func()
		tick = func() {
			if g != b.gen || t != b.ticks {
				return
			}
			b.timer = e.after(frameEvery, tick)
			e.showKey(i)
		}
		// The first frame comes at delay (at once: the caller draws),
		// then every frameEvery.
		b.timer = e.after(max(delay, frameEvery), tick)
	}
	g, done := b.gen, false
	return func() {
		if done || g != b.gen {
			return
		}
		done = true
		b.n--
		if b.n == 0 {
			shown := !e.d.Clock.Now().Before(b.from)
			e.resetBusy(i)
			if shown {
				e.showKey(i)
			}
		}
	}
}

// resetBusy takes the waits of a key away, with no draw.
func (e *Engine) resetBusy(i int) {
	b := &e.waits[i]
	b.gen++
	b.n = 0
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
}

// stopBusy takes the waits of all keys away.
func (e *Engine) stopBusy() {
	for i := range e.waits {
		e.resetBusy(i)
	}
}

// busyOf gives the lap of a key's ring, 0 to 1, or 0 for none.
func (e *Engine) busyOf(i int) float64 {
	b := &e.waits[i]
	now := e.d.Clock.Now()
	if b.n == 0 || now.Before(b.from) {
		return 0
	}
	lap := now.Sub(b.from) % busyLap
	return max(float64(lap)/float64(busyLap), minRing)
}

// minRing is the ring at the start of a lap: only the faint track.
const minRing = 0.0001

// withBusy puts the waiting ring on a key's view, when no other ring is
// on it.
func (e *Engine) withBusy(i int, k view.Key) view.Key {
	if p := e.busyOf(i); p > 0 && k.Kind == view.KeyFace && k.Face.Hold == 0 && e.gest[i].hold == 0 && !k.Face.Warn {
		k.Face.Hold = p
	}
	return k
}
