package clock

import (
	"context"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestEveryFiresEachPeriodUntilStop(t *testing.T) {
	c := NewFake(start)
	var got []time.Duration
	tk := Every(c, 10*time.Millisecond, func() { got = append(got, c.Now().Sub(start)) })
	c.Advance(35 * time.Millisecond)
	want := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	tk.Stop()
	c.Advance(time.Second)
	if len(got) != 3 {
		t.Errorf("fired after Stop: %v", got)
	}
	if n := c.Pending(); n != 0 {
		t.Errorf("%d timers pending after Stop", n)
	}
}

func TestEveryStopInsideF(t *testing.T) {
	c := NewFake(start)
	n := 0
	var tk *Ticker
	tk = Every(c, time.Second, func() {
		n++
		tk.Stop()
	})
	c.Advance(5 * time.Second)
	if n != 1 {
		t.Errorf("fired %d times, want 1", n)
	}
}

func TestSleep(t *testing.T) {
	c := NewFake(start)
	done := make(chan bool)
	go func() { done <- Sleep(context.Background(), c, time.Second) }()
	for c.Pending() == 0 {
		runtime.Gosched()
	}
	c.Advance(time.Second)
	if !<-done {
		t.Error("Sleep gave false after the time")
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- Sleep(ctx, c, time.Second) }()
	for c.Pending() == 0 {
		runtime.Gosched()
	}
	cancel()
	if <-done {
		t.Error("Sleep gave true after the end of ctx")
	}
	if n := c.Pending(); n != 0 {
		t.Errorf("%d timers pending after the end of ctx", n)
	}
}
