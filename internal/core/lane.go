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
	queue []chan struct{}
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
	l.queue = append(l.queue, turn)
	l.mu.Unlock()
	select {
	case <-turn:
		return l.releaser(), nil
	case <-ctx.Done():
		l.mu.Lock()
		for i, c := range l.queue {
			if c == turn {
				l.queue = append(l.queue[:i], l.queue[i+1:]...)
				l.mu.Unlock()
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
			close(next)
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
}

// NewLanes gives an empty set of device lanes.
func NewLanes() *Lanes { return &Lanes{byName: map[string]*Lane{}} }

// Device gives the lane of a device, the same one for each call with
// the same name.
func (l *Lanes) Device(name string) *Lane {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := l.byName[name]; d != nil {
		return d
	}
	d := NewLane()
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
