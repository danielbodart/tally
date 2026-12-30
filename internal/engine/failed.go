package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/input"
)

// The failure mark: a key with the state "failed" (config.FailedState)
// shows that state after its press failed, with the failure look of the
// theme. It does not block: any input clears it and also does its usual
// work. A key press, a dial push or turn and a strip touch clear the
// mark of every key, and a key press also closes a work queue that
// ended. A new press of the key itself starts again. With no input, the
// mark goes after theme.strip.failMs. A key with no "failed" state
// shows the short failure face instead (see warner).
//
// Only the newest press of a key sets the mark: a press that a newer
// press of the key overtook, or that a new work queue stopped, does not.

// failMark is the failure mark of one key.
type failMark struct {
	on    bool
	timer clock.Timer
	gen   int
}

// failFor is the longest time that a failure mark or a failed work
// queue stays (theme.strip.failMs).
func (e *Engine) failFor() time.Duration {
	return time.Duration(e.look.Theme.Strip.FailFor * float64(time.Millisecond))
}

// markFailed sets the failure mark of a key, and draws it.
func (c *commandKey) markFailed() {
	e := c.e
	m := &c.fail
	m.on = true
	m.gen++
	if m.timer != nil {
		m.timer.Stop()
	}
	g := m.gen
	m.timer = e.after(e.failFor(), func() {
		if g == m.gen {
			c.clearFailed()
		}
	})
	if !containsKey(e.failed, c) {
		e.failed = append(e.failed, c)
	}
	c.draw()
}

// clearFailed takes the failure mark of a key away, and draws the key.
func (c *commandKey) clearFailed() {
	m := &c.fail
	m.gen++
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if !m.on {
		return
	}
	m.on = false
	c.draw()
}

func containsKey(l []*commandKey, c *commandKey) bool {
	for _, k := range l {
		if k == c {
			return true
		}
	}
	return false
}

// clearFailures clears the failure marks at an input: a key down, a
// dial down or turn, or a strip tap. A key down also closes a work
// queue that ended: the strip shows its controls again. A touch, a push
// and a turn close the queue by the rules of the strip view (see
// stripInput).
func (d *deck) clearFailures(k input.Kind) {
	switch k {
	case input.KeyDown, input.DialDown, input.DialTurn, input.StripTap:
	default:
		return
	}
	marks := d.e.failed
	d.e.failed = nil
	for _, c := range marks {
		c.clearFailed()
	}
	if k == input.KeyDown && d.strip.q.run != 0 && d.strip.q.ended && d.mode == nil {
		d.stopQueue()
		if d.strip.on && d.strip.v.Queue {
			d.hideStrip()
		}
	}
}
