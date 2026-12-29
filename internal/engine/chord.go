package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
)

// The chord: dial 1 and dial 4 (indexes 0 and 3) pushed together. It
// enters the configuration mode, and in the mode it saves and leaves.
// Held for DiscardAfter in the mode, it discards the changes and leaves.
// So that the chord does not also run their press commands, these two
// dials press on release, and not at all when they were part of a chord.
const (
	// ChordWindow is the longest time from the first push to the second.
	ChordWindow = 400 * time.Millisecond
	// DiscardAfter is how long the chord is held in the mode to discard.
	DiscardAfter = 2 * time.Second
)

// ChordDials are the dials of the chord.
var ChordDials = [2]int{0, 3}

func isChordDial(i int) bool { return i == ChordDials[0] || i == ChordDials[1] }

func otherChordDial(i int) int {
	if i == ChordDials[0] {
		return ChordDials[1]
	}
	return ChordDials[0]
}

// hold is the push of one dial.
type hold struct {
	down bool
	at   time.Time
	// chord tells that the push was part of a chord, so its release does
	// not press.
	chord bool
	// quiet tells that the push closed the strip view: its release does
	// not press, but the push can still start a chord.
	quiet bool
}

// chord takes the push (down) or release of a chord dial.
func (e *Engine) chord(i int, down bool) {
	h := &e.holds[i]
	if down {
		now := e.d.Clock.Now()
		*h = hold{down: true, at: now}
		o := &e.holds[otherChordDial(i)]
		if !o.down || o.chord || now.Sub(o.at) > ChordWindow {
			return
		}
		h.chord, o.chord = true, true
		if e.mode == nil {
			e.enter()
		} else {
			e.mode.chordHeld()
		}
		return
	}
	if !h.down {
		return
	}
	h.down = false
	if !h.chord {
		if !h.quiet {
			e.press(i)
		}
		return
	}
	if m := e.mode; m != nil && m.armed {
		e.leave(true, "chord")
	}
}

// discardTimer is the time of a chord held in the mode.
type discardTimer struct {
	timer clock.Timer
	gen   int
}

func (d *discardTimer) stop() {
	d.gen++
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}
