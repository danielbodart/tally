package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The frames of the ring that laps round what runs (see running.go). All the
// rings of the deck share one clock, which runs only while one shows and the
// deck is awake.
type laps struct {
	timer clock.Timer
	gen   int
}

// syncLaps starts the clock when a ring shows, and stops it when none does.
func (d *deck) syncLaps() {
	l := &d.laps
	run := !d.sleep.asleep && d.lapping()
	switch {
	case run && l.timer == nil:
		d.scheduleLaps()
	case !run && l.timer != nil:
		l.gen++
		l.timer.Stop()
		l.timer = nil
	}
}

func (d *deck) lapping() bool {
	for _, k := range d.keys {
		if k != nil && !k.from.IsZero() {
			return true
		}
	}
	return d.strip.on && d.strip.v.Runs()
}

func (d *deck) scheduleLaps() {
	g := d.laps.gen
	d.laps.timer = d.e.after(frameEvery, func() {
		if g != d.laps.gen {
			return
		}
		d.scheduleLaps()
		for i, k := range d.keys {
			if k != nil && !k.from.IsZero() {
				d.showKey(i)
			}
		}
		if d.strip.on && d.strip.v.Runs() {
			d.drawSteps()
		}
	})
}

// followLap starts the ring of a key at the top when the key begins to wait.
func (k *deckKey) followLap(f view.Face) {
	switch waits := k.model.waits(f); {
	case !waits:
		k.from = time.Time{}
	case k.from.IsZero():
		k.from = k.deck.e.now()
	}
}

// withLap puts the ring on a key's view, when no other ring is on it.
func (d *deck) withLap(i int, v view.Key) view.Key {
	if k := d.keys[i]; k != nil && !k.from.IsZero() && v.Kind == view.KeyFace && v.Face.Hold == 0 {
		v.Face.Hold, v.Face.RingTone = lapAt(d.e.now().Sub(k.from)), theme.RunningTone
	}
	return v
}
