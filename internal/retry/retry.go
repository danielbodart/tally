// Package retry runs a source again after it ends, with a wait that
// grows: 1 s at first, then twice the last wait, up to 30 s.
package retry

import (
	"context"
	"time"

	"github.com/danielbodart/tally/internal/clock"
)

// Backoff is the wait before a source starts again after it ended: 1 s
// at first, then twice the last wait, up to 30 s. A run of more than 30 s
// takes the wait back to 1 s. The zero Backoff is ready to use.
type Backoff struct {
	next time.Duration
}

// The limits of Backoff.
const (
	First = time.Second
	Max   = 30 * time.Second
)

// Next gives the wait after a run of the length given.
func (b *Backoff) Next(ran time.Duration) time.Duration {
	if b.next == 0 || ran > Max {
		b.next = First
	}
	w := b.next
	b.next = min(2*b.next, Max)
	return w
}

// Loop calls run until ctx ends or run gives false. After each run that
// gives true, it waits the Backoff for the length of that run. run writes
// its own log lines. Loop returns when it stops.
func Loop(ctx context.Context, clk clock.Clock, run func() bool) {
	var b Backoff
	for ctx.Err() == nil {
		began := clk.Now()
		if !run() || ctx.Err() != nil {
			return
		}
		if !clock.Sleep(ctx, clk, b.Next(clk.Now().Sub(began))) {
			return
		}
	}
}
