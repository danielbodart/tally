package clock

import (
	"reflect"
	"sync"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

func TestTimersFireInTimeOrderAtTheirTime(t *testing.T) {
	c := NewFake(start)
	var got []string
	at := func(name string) func() {
		return func() { got = append(got, name+"@"+c.Now().Sub(start).String()) }
	}
	c.AfterFunc(30*time.Millisecond, at("c"))
	c.AfterFunc(10*time.Millisecond, at("a"))
	c.AfterFunc(10*time.Millisecond, at("b"))
	c.AfterFunc(100*time.Millisecond, at("late"))
	c.Advance(50 * time.Millisecond)
	want := []string{"a@10ms", "b@10ms", "c@30ms"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if c.Now() != start.Add(50*time.Millisecond) {
		t.Errorf("now = %v", c.Now())
	}
	if c.Pending() != 1 {
		t.Errorf("pending = %d", c.Pending())
	}
}

func TestStopPreventsTheFire(t *testing.T) {
	c := NewFake(start)
	fired := false
	tm := c.AfterFunc(time.Second, func() { fired = true })
	if !tm.Stop() {
		t.Error("first Stop is false")
	}
	if tm.Stop() {
		t.Error("second Stop is true")
	}
	c.Advance(2 * time.Second)
	if fired {
		t.Error("a stopped timer fired")
	}
}

func TestATimerCanStartATimerThatFallsDueInTheSameAdvance(t *testing.T) {
	c := NewFake(start)
	var ticks []time.Duration
	var tick func()
	tick = func() {
		ticks = append(ticks, c.Now().Sub(start))
		c.AfterFunc(time.Second, tick)
	}
	c.AfterFunc(time.Second, tick)
	c.Advance(3500 * time.Millisecond)
	want := []time.Duration{time.Second, 2 * time.Second, 3 * time.Second}
	if !reflect.DeepEqual(ticks, want) {
		t.Fatalf("got %v, want %v", ticks, want)
	}
}

func TestAdvanceEachWaitsForTheWorkOfATimer(t *testing.T) {
	c := NewFake(start)
	work, done := make(chan struct{}), make(chan struct{})
	var ticks []time.Duration
	go func() { // as the loop of an engine
		for range work {
			ticks = append(ticks, c.Now().Sub(start))
			c.AfterFunc(time.Second, func() { work <- struct{}{} })
			done <- struct{}{}
		}
	}()
	c.AfterFunc(time.Second, func() { work <- struct{}{} })
	c.AdvanceEach(3500*time.Millisecond, func() { <-done })
	if want := []time.Duration{time.Second, 2 * time.Second, 3 * time.Second}; !reflect.DeepEqual(ticks, want) {
		t.Fatalf("got %v, want %v", ticks, want)
	}
}

func TestATimerAtExactlyTheEndFires(t *testing.T) {
	c := NewFake(start)
	fired := false
	c.AfterFunc(time.Second, func() { fired = true })
	c.Advance(time.Second)
	if !fired {
		t.Error("did not fire")
	}
}

func TestFakeIsSafeForManyGoroutines(t *testing.T) {
	c := NewFake(start)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.AfterFunc(time.Duration(j)*time.Millisecond, func() {}).Stop()
				_ = c.Now()
			}
		}()
	}
	c.Advance(time.Second)
	wg.Wait()
}

func TestRealClockFires(t *testing.T) {
	done := make(chan struct{})
	Real().AfterFunc(0, func() { close(done) })
	<-done
}
