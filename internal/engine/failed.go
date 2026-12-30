package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
)

// The failure mark: a key with the state "failed" (config.FailedState)
// shows that state after its press failed, with the failure look of the
// theme. It does not block. A key with no "failed" state shows the short
// failure face instead (see warner).
//
// The mark of a press whose steps are in the work queue lives as long as they
// do: see work.go. No time and no other input ends it. The mark of another
// press, such as a single action, goes at the next input on any surface, or
// after theme.strip.failMs.
//
// Only the newest press of a key sets the mark: a press that a newer
// press of the key overtook, or that a new work queue stopped, does not.

// failMark is the failure mark of one key.
type failMark struct {
	on    bool
	timer clock.Timer
	gen   int
}

// failFor is the longest time that the failure mark of a press with no steps
// stays (theme.strip.failMs).
func (e *Engine) failFor() time.Duration {
	return time.Duration(e.look.Theme.Strip.FailFor * float64(time.Millisecond))
}

// markFailed sets the failure mark of a key, and draws it.
func (c *keyModel) markFailed() {
	e := c.e
	m := &c.fail
	m.on = true
	m.gen++
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	c.draw()
	if e.work.failedOf(c) {
		return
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
}

// clearFailed takes the failure mark of a key away, and draws the key.
func (c *keyModel) clearFailed() {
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

func containsKey(l []*keyModel, c *keyModel) bool {
	for _, k := range l {
		if k == c {
			return true
		}
	}
	return false
}

// clearFailures clears the failure mark of every key whose press has no steps
// in the work queue. A surface calls it at an input.
func (e *Engine) clearFailures() {
	marks := e.failed
	e.failed = nil
	for _, c := range marks {
		if !e.work.failedOf(c) {
			c.clearFailed()
		}
	}
}
