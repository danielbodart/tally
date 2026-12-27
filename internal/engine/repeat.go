package engine

import (
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/clock"
)

// repeat calls a function every period, as setInterval does: at start +
// period, start + 2 periods, and so on. f runs in the timer's goroutine.
type repeat struct {
	mu      sync.Mutex
	timer   clock.Timer
	stopped bool
}

func every(clk clock.Clock, period time.Duration, f func()) *repeat {
	r := &repeat{}
	var tick func()
	tick = func() {
		r.mu.Lock()
		if r.stopped {
			r.mu.Unlock()
			return
		}
		r.timer = clk.AfterFunc(period, tick)
		r.mu.Unlock()
		f()
	}
	r.mu.Lock()
	r.timer = clk.AfterFunc(period, tick)
	r.mu.Unlock()
	return r
}

func (r *repeat) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	r.timer.Stop()
}
