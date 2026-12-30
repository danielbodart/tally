package core

import (
	"context"
	"slices"
	"sync"
	"testing"
)

// Callers of one lane go one at a time, in the order they came.
func TestLaneIsFIFO(t *testing.T) {
	l := NewLane()
	first, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := l.Acquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			release()
		}()
		// Wait until caller i is in the queue, so the order is known.
		for {
			l.mu.Lock()
			n := len(l.queue)
			l.mu.Unlock()
			if n == i+1 {
				break
			}
			<-yield()
		}
	}
	first()
	first() // a second release does nothing
	wg.Wait()
	if !slices.Equal(order, []int{0, 1, 2, 3, 4}) {
		t.Errorf("order %v", order)
	}
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
}

// yield gives a closed channel: a receive from it lets other goroutines
// run, with no wait for time.
func yield() <-chan struct{} {
	done := make(chan struct{})
	go close(done)
	return done
}

// Two lanes never wait for each other: two devices overlap.
func TestTwoLanesOverlap(t *testing.T) {
	a, b := NewLane(), NewLane()
	ra, err := a.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rb, err := b.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ra()
	rb()
}

// A caller whose ctx ends leaves the queue, and the lane goes on.
func TestLaneAcquireEndsWithCtx(t *testing.T) {
	l := NewLane()
	held, _ := l.Acquire(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := l.Acquire(ctx)
		done <- err
	}()
	cancel()
	if err := <-done; err == nil {
		t.Error("no error")
	}
	held()
	r, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r()
}

// sendLog keeps the order of the sends.
type sendLog struct {
	mu  sync.Mutex
	log []string
}

func (s *sendLog) add(l string) { s.mu.Lock(); s.log = append(s.log, l); s.mu.Unlock() }

func (s *sendLog) get() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.log...)
}

// Two commands to one device are ordered, also on two transports: the
// second starts only after the first ends.
func TestDeviceLaneOrdersCommandsToOneDevice(t *testing.T) {
	lanes := NewLanes(nil)
	if lanes.Device("sky") != lanes.Device("sky") || lanes.Device("sky") == lanes.Device("screen") {
		t.Fatal("Device must give one lane per name")
	}
	ir, cec := NewLane(), NewLane()
	first, err := AcquireBoth(context.Background(), lanes.Device("sky"), ir)
	if err != nil {
		t.Fatal(err)
	}
	var log sendLog
	done := make(chan struct{})
	go func() {
		defer close(done)
		release, err := AcquireBoth(context.Background(), lanes.Device("sky"), cec)
		if err != nil {
			t.Error(err)
			return
		}
		log.add("second")
		release()
	}()
	waitQueued(lanes.Device("sky"), 1)
	// The CEC transport is free: only the device lane holds the second.
	if r, err := cec.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	} else {
		r()
	}
	log.add("first ends")
	first()
	<-done
	if got := log.get(); !slices.Equal(got, []string{"first ends", "second"}) {
		t.Errorf("order %v", got)
	}
}

// Two devices on one transport take turns: the transport lane holds the
// second.
func TestTwoDevicesOnOneTransportTakeTurns(t *testing.T) {
	lanes := NewLanes(nil)
	ir := NewLane()
	first, err := AcquireBoth(context.Background(), lanes.Device("sky"), ir)
	if err != nil {
		t.Fatal(err)
	}
	var log sendLog
	done := make(chan struct{})
	go func() {
		defer close(done)
		release, err := AcquireBoth(context.Background(), lanes.Device("screen"), ir)
		if err != nil {
			t.Error(err)
			return
		}
		log.add("screen")
		release()
	}()
	waitQueued(ir, 1)
	log.add("sky ends")
	first()
	<-done
	if got := log.get(); !slices.Equal(got, []string{"sky ends", "screen"}) {
		t.Errorf("order %v", got)
	}
}

// Two devices on two transports overlap: both hold their lanes at once.
func TestTwoDevicesOnTwoTransportsOverlap(t *testing.T) {
	lanes := NewLanes(nil)
	a, err := AcquireBoth(context.Background(), lanes.Device("sky"), NewLane())
	if err != nil {
		t.Fatal(err)
	}
	b, err := AcquireBoth(context.Background(), lanes.Device("denon"), NewLane())
	if err != nil {
		t.Fatal(err)
	}
	a()
	b()
	a() // a second release does nothing
}

// A command whose ctx ends while it waits for the transport gives back
// its device lane.
func TestAcquireBothGivesBackTheDeviceLane(t *testing.T) {
	lanes := NewLanes(nil)
	ir := NewLane()
	held, _ := ir.Acquire(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := AcquireBoth(ctx, lanes.Device("sky"), ir)
		done <- err
	}()
	waitQueued(ir, 1)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("no error")
	}
	r, err := lanes.Device("sky").Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r()
	held()
}

// waitQueued waits until n callers wait in a lane.
func waitQueued(l *Lane, n int) {
	for {
		l.mu.Lock()
		q := len(l.queue)
		l.mu.Unlock()
		if q >= n {
			return
		}
		<-yield()
	}
}
