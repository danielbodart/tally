package retry

import (
	"context"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
)

func TestBackoff(t *testing.T) {
	var b Backoff
	var got []time.Duration
	for range 7 {
		got = append(got, b.Next(time.Second))
	}
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30}
	for i := range want {
		want[i] *= time.Second
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if w := b.Next(31 * time.Second); w != time.Second {
		t.Errorf("after a long run: %v", w)
	}
	if w := b.Next(30 * time.Second); w != 2*time.Second {
		t.Errorf("a run of exactly 30 s does not reset: %v", w)
	}
}

var start = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// waitPending waits until the loop sleeps.
func waitPending(clk *clock.Fake) {
	for clk.Pending() == 0 {
		runtime.Gosched()
	}
}

func TestLoopWaitsTheBackoffBetweenRuns(t *testing.T) {
	clk := clock.NewFake(start)
	runs := make(chan time.Duration, 10)
	done := make(chan struct{})
	go func() {
		defer close(done)
		n := 0
		Loop(context.Background(), clk, func() bool {
			runs <- clk.Now().Sub(start)
			n++
			return n < 4
		})
	}()
	var got []time.Duration
	for len(got) < 4 {
		select {
		case d := <-runs:
			got = append(got, d)
		default:
			if clk.Pending() > 0 {
				clk.Advance(time.Second)
			} else {
				runtime.Gosched()
			}
		}
	}
	<-done
	want := []time.Duration{0, 1 * time.Second, 3 * time.Second, 7 * time.Second}
	if !slices.Equal(got, want) {
		t.Errorf("runs at %v, want %v", got, want)
	}
}

func TestLoopStopsWhenCtxEnds(t *testing.T) {
	clk := clock.NewFake(start)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	n := 0
	go func() {
		defer close(done)
		Loop(ctx, clk, func() bool { n++; return true })
	}()
	waitPending(clk)
	cancel()
	<-done
	if n != 1 {
		t.Errorf("%d runs, want 1", n)
	}
	if p := clk.Pending(); p != 0 {
		t.Errorf("%d timers pending", p)
	}
}
