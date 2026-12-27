package clock

import (
	"context"
	"sync"
	"time"
)

// Sleep waits for d or the end of ctx. It is false when ctx ended.
func Sleep(ctx context.Context, clk Clock, d time.Duration) bool {
	done := make(chan struct{})
	t := clk.AfterFunc(d, func() { close(done) })
	select {
	case <-done:
		return true
	case <-ctx.Done():
		t.Stop()
		return false
	}
}

// Ticker calls a function every period. Every starts it.
type Ticker struct {
	mu      sync.Mutex
	timer   Timer
	stopped bool
}

// Every calls f every period, as setInterval does: at start + period,
// start + 2 periods, and so on. f runs in the timer's goroutine. The
// next timer starts before f runs, so a slow f does not move the times.
func Every(clk Clock, period time.Duration, f func()) *Ticker {
	t := &Ticker{}
	var tick func()
	tick = func() {
		t.mu.Lock()
		if t.stopped {
			t.mu.Unlock()
			return
		}
		t.timer = clk.AfterFunc(period, tick)
		t.mu.Unlock()
		f()
	}
	t.mu.Lock()
	t.timer = clk.AfterFunc(period, tick)
	t.mu.Unlock()
	return t
}

// Stop stops the ticker. f does not start again after Stop returns. A
// call of f that already started can still be in progress.
func (t *Ticker) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
	t.timer.Stop()
}
