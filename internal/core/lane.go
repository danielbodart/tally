package core

import (
	"context"
	"sync"
)

// Lane lets one caller at a time use a device that takes one request
// at a time, such as a telnet link or an IR emitter. The callers go in
// the order they came (FIFO). A caller blocks only its own goroutine.
// Each device has its own lane, so two devices never wait for each
// other. A module owns its lanes.
type Lane struct {
	mu    sync.Mutex
	held  bool
	queue []waiter
	// park, if it is not nil, counts a caller that waits as parked (see
	// Executor.Park): it waits for the caller that holds the lane, and
	// that one counts as work, or is parked itself.
	park func() (unpark func())
}

// waiter is a caller that waits for its turn.
type waiter struct {
	turn   chan struct{}
	unpark func()
}

// NewLane gives a free lane.
func NewLane() *Lane { return &Lane{} }

// Acquire waits for the lane. release gives it to the next caller; a
// second call of release does nothing. When ctx ends first, Acquire
// gives ctx's error and the caller has no turn.
func (l *Lane) Acquire(ctx context.Context) (release func(), err error) {
	l.mu.Lock()
	if !l.held {
		l.held = true
		l.mu.Unlock()
		return l.releaser(), nil
	}
	turn := make(chan struct{})
	w := waiter{turn: turn, unpark: func() {}}
	if l.park != nil {
		w.unpark = l.park()
	}
	l.queue = append(l.queue, w)
	l.mu.Unlock()
	select {
	case <-turn:
		return l.releaser(), nil
	case <-ctx.Done():
		l.mu.Lock()
		for i, c := range l.queue {
			if c.turn == turn {
				l.queue = append(l.queue[:i], l.queue[i+1:]...)
				l.mu.Unlock()
				w.unpark()
				return nil, ctx.Err()
			}
		}
		l.mu.Unlock()
		// The turn came at the same time: pass it on.
		<-turn
		l.releaser()()
		return nil, ctx.Err()
	}
}

func (l *Lane) releaser() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if len(l.queue) == 0 {
				l.held = false
				return
			}
			next := l.queue[0]
			l.queue = l.queue[1:]
			// Unpark on the goroutine that gives the turn, before its
			// work can end, so a Settle waits for the next caller.
			next.unpark()
			close(next.turn)
		})
	}
}

// Lanes are the device lanes of one engine: one Lane per target device
// (for example "sky", "screen" or "projector"), by name. Every command
// to a device, by any transport (IR, CEC, the network), takes the
// device's lane, so two commands to one device never overlap. Modules
// share them through the host. A transport lane (the IR queue, the CEC
// adapter, a telnet link) is private to its module. Lanes makes a
// device lane at its first use. It is safe from any goroutine.
type Lanes struct {
	mu     sync.Mutex
	byName map[string]*Lane
	park   func() (unpark func())
}

// NewLanes gives an empty set of device lanes. park (it may be nil)
// counts a caller that waits for a lane as parked.
func NewLanes(park func() (unpark func())) *Lanes {
	return &Lanes{byName: map[string]*Lane{}, park: park}
}

// Device gives the lane of a device, the same one for each call with
// the same name.
func (l *Lanes) Device(name string) *Lane {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := l.byName[name]; d != nil {
		return d
	}
	d := &Lane{park: l.park}
	l.byName[name] = d
	return d
}

// AcquireBoth takes the device lane, THEN the transport lane: always in
// this order, so two commands cannot deadlock. release gives back both,
// the transport first. nil lanes are skipped. When ctx ends first, it
// gives ctx's error and holds no lane.
func AcquireBoth(ctx context.Context, device, transport *Lane) (release func(), err error) {
	relDevice := func() {}
	if device != nil {
		if relDevice, err = device.Acquire(ctx); err != nil {
			return nil, err
		}
	}
	relTransport := func() {}
	if transport != nil {
		if relTransport, err = transport.Acquire(ctx); err != nil {
			relDevice()
			return nil, err
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			relTransport()
			relDevice()
		})
	}, nil
}
