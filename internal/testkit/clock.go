package testkit

import (
	"time"

	"github.com/danielbodart/tally/internal/clock"
)

// SettledClock is a fake clock for an engine under test. After each
// timer function it calls Settle, which waits until the engine has no
// work. Then the work of a timer is done before the clock fires the next
// timer, as with a real clock. Without the settle, the loop of the
// engine runs while the clock moves on: a timer that the loop starts
// can fall in the past and not fire in that Advance, and the loop reads
// a later time. The order of the two then changes from run to run.
type SettledClock struct {
	*clock.Fake
	// Settle waits until the engine has no work.
	Settle func()
}

// AfterFunc starts a timer that calls f and then Settle.
func (c SettledClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	return c.Fake.AfterFunc(d, func() {
		f()
		c.Settle()
	})
}
