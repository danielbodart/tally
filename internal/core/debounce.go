package core

import (
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/clock"
)

// TopicDebounce is the quiet time after the last event of a burst
// before the listeners of a topic, or of a follow command, run.
const TopicDebounce = 50 * time.Millisecond

// Debounce calls fn once, a window after the last of a burst of calls.
// Call and Stop are safe from any goroutine. fn runs on the clock's timer
// goroutine.
type Debounce struct {
	clk    clock.Clock
	window time.Duration
	fn     func()

	mu      sync.Mutex
	timer   clock.Timer
	gen     int
	calls   int
	stopped bool
}

// NewDebounce gives a Debounce of fn over a window.
func NewDebounce(clk clock.Clock, window time.Duration, fn func()) *Debounce {
	return &Debounce{clk: clk, window: window, fn: fn}
}

// Call starts the window again.
func (d *Debounce) Call() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	if d.stopped {
		return
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	d.gen++
	g := d.gen
	d.timer = d.clk.AfterFunc(d.window, func() {
		d.mu.Lock()
		if g != d.gen || d.stopped {
			d.mu.Unlock()
			return
		}
		d.timer = nil
		d.mu.Unlock()
		d.fn()
	})
}

// Calls gives the number of calls so far, also after Stop. Tests use it
// to wait until a source's goroutine has taken its events.
func (d *Debounce) Calls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

// Cancel drops a window that has not ended: fn does not run for the
// calls before it. A later Call starts a new window.
func (d *Debounce) Cancel() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gen++
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

// Stop ends the window: a window that has not ended does not call fn.
func (d *Debounce) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
	}
}
