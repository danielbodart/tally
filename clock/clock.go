// Package clock gives the time and timers through an interface, so tests
// move time by hand and never sleep.
package clock

import (
	"sort"
	"sync"
	"time"
)

// Clock tells the time and starts timers.
type Clock interface {
	Now() time.Time
	// AfterFunc calls f once, in its own goroutine, after d.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is a timer that AfterFunc started.
type Timer interface {
	// Stop stops the timer. It is false if the timer already fired or stopped.
	Stop() bool
}

// Real gives the system clock.
func Real() Clock { return realClock{} }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// Fake is a clock that moves only when Advance is called. Timers fire in
// the goroutine that calls Advance, in time order; timers with the same
// time fire in the order they started. A timer function can start and
// stop timers. Fake is safe for use by many goroutines.
type Fake struct {
	mu     sync.Mutex
	now    time.Time
	seq    uint64
	timers map[*fakeTimer]struct{}
}

// NewFake gives a fake clock that starts at the time given.
func NewFake(start time.Time) *Fake {
	return &Fake{now: start, timers: map[*fakeTimer]struct{}{}}
}

type fakeTimer struct {
	clock *Fake
	at    time.Time
	seq   uint64
	f     func()
}

// Now gives the fake time.
func (c *Fake) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// AfterFunc starts a timer that fires when Advance reaches now + d.
func (c *Fake) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	t := &fakeTimer{clock: c, at: c.now.Add(d), seq: c.seq, f: f}
	c.timers[t] = struct{}{}
	return t
}

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	_, ok := t.clock.timers[t]
	delete(t.clock.timers, t)
	return ok
}

// Advance moves the time on by d. Each timer that falls due fires at its
// own time: Now gives that time while its function runs.
func (c *Fake) Advance(d time.Duration) { c.AdvanceEach(d, func() {}) }

// AdvanceEach is Advance, with a call of settled after each timer. If a
// timer only gives work to another goroutine, settled must wait for that
// work: else the time moves on while the work reads it or starts a timer.
func (c *Fake) AdvanceEach(d time.Duration, settled func()) {
	c.mu.Lock()
	end := c.now.Add(d)
	for {
		t := c.next(end)
		if t == nil {
			break
		}
		delete(c.timers, t)
		c.now = t.at
		c.mu.Unlock()
		t.f()
		settled()
		c.mu.Lock()
	}
	c.now = end
	c.mu.Unlock()
}

// next gives the first timer due at or before end, or nil. The caller holds mu.
func (c *Fake) next(end time.Time) *fakeTimer {
	var due []*fakeTimer
	for t := range c.timers {
		if !t.at.After(end) {
			due = append(due, t)
		}
	}
	if len(due) == 0 {
		return nil
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].at.Equal(due[j].at) {
			return due[i].at.Before(due[j].at)
		}
		return due[i].seq < due[j].seq
	})
	return due[0]
}

// Pending gives the number of timers that have not fired or stopped.
func (c *Fake) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}
