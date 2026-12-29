package ir

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	wire "github.com/danielbodart/tally/driver/ir"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/retry"
)

// queue is the one IR queue of the room. The emitters are its
// consumers: each one sends one signal at a time. A send waits in the
// order it came (FIFO) for a free emitter of its routes. A send that an
// emitter cannot serve does not hold up the sends behind it that the
// emitter can serve.
type queue struct {
	emitters []*emitter

	// onWait runs after a send starts to wait; see mod.onWait.
	onWait func()

	mu      sync.Mutex
	waiting []*waiter
	closed  bool
}

// route is an emitter that reaches a device, with the mask of its ports
// (0 is the device's own choice).
type route struct {
	e    *emitter
	mask uint32
}

// waiter is a send that waits for an emitter.
type waiter struct {
	routes []route
	got    chan turn
}

// turn is an emitter that a send holds, or why it has none.
type turn struct {
	r   route
	at  *attached
	err error
}

// send takes a free emitter of routes, sends sig on it and gives it
// back.
func (q *queue) send(ctx context.Context, routes []route, sig wire.Signal, duty int) error {
	t, err := q.take(ctx, routes)
	if err != nil {
		return err
	}
	defer q.give(t.r.e)
	return t.r.e.transmit(ctx, t.at, t.r.mask, sig, duty)
}

// take waits for a free emitter of routes. With no present emitter in
// routes, it fails at once.
func (q *queue) take(ctx context.Context, routes []route) (turn, error) {
	q.mu.Lock()
	if t, ok := q.free(routes); ok {
		t.r.e.busy = true
		q.mu.Unlock()
		t.r.e.changed()
		return t, nil
	}
	if !present(routes) {
		q.mu.Unlock()
		return turn{}, absent(routes)
	}
	w := &waiter{routes: routes, got: make(chan turn, 1)}
	q.waiting = append(q.waiting, w)
	q.mu.Unlock()
	if q.onWait != nil {
		q.onWait()
	}
	select {
	case t := <-w.got:
		return t, t.err
	case <-ctx.Done():
	}
	q.mu.Lock()
	for i, x := range q.waiting {
		if x == w {
			q.waiting = append(q.waiting[:i], q.waiting[i+1:]...)
			q.mu.Unlock()
			return turn{}, ctx.Err()
		}
	}
	q.mu.Unlock()
	// The turn came at the same time: give it to the next send.
	if t := <-w.got; t.err == nil {
		q.give(t.r.e)
	}
	return turn{}, ctx.Err()
}

// free gives the first free, present emitter of routes. q.mu is held.
func (q *queue) free(routes []route) (turn, bool) {
	for _, r := range routes {
		if r.e.at != nil && !r.e.busy {
			return turn{r: r, at: r.e.at}, true
		}
	}
	return turn{}, false
}

// present tells if an emitter of routes is there. q.mu is held.
func present(routes []route) bool {
	for _, r := range routes {
		if r.e.at != nil {
			return true
		}
	}
	return false
}

// absent is the error of a send with no present emitter.
func absent(routes []route) error {
	names := make([]string, 0, len(routes))
	for _, r := range routes {
		names = append(names, r.e.Name+" ("+r.e.Device+")")
	}
	if len(names) == 1 {
		return errors.New("the IR emitter " + names[0] + " is absent")
	}
	return errors.New("the IR emitters " + strings.Join(names, ", ") + " are absent")
}

// give frees an emitter, and gives it to the first send that waits for
// it.
func (q *queue) give(e *emitter) {
	q.mu.Lock()
	e.busy = false
	changed := q.dispatch()
	q.mu.Unlock()
	e.changed()
	for _, c := range changed {
		c.changed()
	}
}

// dispatch gives the free emitters to the sends that wait, in order,
// and fails the sends that no present emitter can serve. It gives the
// emitters that it made busy. q.mu is held.
func (q *queue) dispatch() []*emitter {
	var busy []*emitter
	keep := q.waiting[:0]
	for _, w := range q.waiting {
		if t, ok := q.free(w.routes); ok {
			t.r.e.busy = true
			busy = append(busy, t.r.e)
			w.got <- t
			continue
		}
		if !present(w.routes) {
			w.got <- turn{err: absent(w.routes)}
			continue
		}
		keep = append(keep, w)
	}
	clear(q.waiting[len(keep):])
	q.waiting = keep
	return busy
}

// closeAll closes every emitter's device, at the stop. No device
// attaches after it.
func (q *queue) closeAll() {
	q.mu.Lock()
	q.closed = true
	var ats []*attached
	for _, e := range q.emitters {
		if e.at != nil {
			ats = append(ats, e.at)
			e.at = nil
		}
	}
	q.mu.Unlock()
	for _, at := range ats {
		at.lose()
	}
}

// emitter is one LIRC device that sends: a consumer of the queue.
type emitter struct {
	mt *mounted
	Emitter

	// at and busy are q.mu's: the open device, or nil when absent, and
	// whether a send holds the emitter.
	at   *attached
	busy bool
	// quiet is the end of the gap after the last frame: the next send
	// waits for it, so two presses do not merge. Only the send that
	// holds the emitter uses it.
	quiet time.Time

	// The loop owns the rest: the emits of the open sources, by id, and
	// the state that they have.
	emits map[int]func(state.State)
	next  int
	shown state.State
}

// attached is one open device of an emitter.
type attached struct {
	dev Device
	// all is the mask of every port of the device, for an emitter with
	// no "ports"; 0 when the device cannot choose.
	all  uint32
	once sync.Once
	gone chan struct{}
}

// lose closes the device, once. Its watch ends.
func (a *attached) lose() {
	a.once.Do(func() {
		close(a.gone)
		_ = a.dev.Close()
	})
}

func (e *emitter) q() *queue { return e.mt.q }

// state gives the state of the source.
func (e *emitter) state() state.State {
	e.q().mu.Lock()
	name := Ready
	switch {
	case e.at == nil:
		name = Absent
	case e.busy:
		name = Busy
	}
	e.q().mu.Unlock()
	return state.New(name, "device", e.Device)
}

// changed emits the state on the loop, if it changed. It is safe from
// any goroutine.
func (e *emitter) changed() {
	e.mt.h.Post(func() {
		st := e.state()
		if st.Equal(e.shown) {
			return
		}
		e.shown = st
		for id := 0; id < e.next; id++ {
			if f := e.emits[id]; f != nil {
				f(st)
			}
		}
	})
}

func (e *emitter) log(msg string) { e.mt.h.Log("ir " + e.Name + ": " + msg) }

// run opens the device, and opens it again with backoff when it fails
// or goes away, until ctx ends.
func (e *emitter) run(ctx context.Context, open func(string) (Device, error)) {
	last := ""
	retry.Loop(ctx, e.mt.h.Clock(), func() bool {
		dev, err := open(e.Device)
		if err == nil && !dev.Can().Send {
			_ = dev.Close()
			err = errors.New(e.Device + " cannot send")
		}
		if err != nil {
			if msg := err.Error(); msg != last {
				last = msg
				e.log(msg)
			}
			return true
		}
		last = ""
		can := dev.Can()
		e.log(e.Device + " is ready")
		if e.Ports != nil && !can.Ports {
			e.log(e.Device + " cannot choose its ports: it sends on all of them")
		}
		at := &attached{dev: dev, gone: make(chan struct{})}
		if e.Ports == nil && can.Ports {
			if n, err := dev.Transmitters(); err == nil && n > 0 {
				at.all = 1<<min(n, 32) - 1
			}
		}
		if !e.attach(at) {
			at.lose()
			return false
		}
		if can.Receive {
			// The watch: a read ends when the device goes away. What it
			// receives goes nowhere; `tally ir learn` reads its own.
			if err := dev.Receive(func(int, bool) {}); err != nil && !errors.Is(err, ErrGone) {
				// The receiver fails, but the device can still send:
				// it stays ready, and a send finds out when it goes.
				e.log(e.Device + " cannot receive, so only a send tells when it goes: " + err.Error())
				<-at.gone
			}
		} else {
			<-at.gone
		}
		e.detach(at)
		if ctx.Err() != nil {
			return false
		}
		e.log(e.Device + " is gone")
		return true
	})
}

// attach makes the device the emitter's. It is false after the stop.
func (e *emitter) attach(at *attached) bool {
	q := e.q()
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	e.at = at
	changed := q.dispatch()
	q.mu.Unlock()
	e.changed()
	for _, c := range changed {
		c.changed()
	}
	return true
}

// detach closes the device, and fails the sends that wait for it alone.
func (e *emitter) detach(at *attached) {
	at.lose()
	q := e.q()
	q.mu.Lock()
	if e.at == at {
		e.at = nil
	}
	changed := q.dispatch()
	q.mu.Unlock()
	e.changed()
	for _, c := range changed {
		c.changed()
	}
}

// transmit sends sig: the carrier, the duty cycle and the ports, then
// each frame, with its gap on the clock. A gone device closes, so the
// emitter opens it again.
func (e *emitter) transmit(ctx context.Context, at *attached, mask uint32, sig wire.Signal, duty int) error {
	if mask == 0 {
		mask = at.all
	}
	err := e.sendFrames(ctx, at.dev, mask, sig, duty)
	if errors.Is(err, ErrGone) {
		e.detach(at)
	}
	return err
}

func (e *emitter) sendFrames(ctx context.Context, dev Device, mask uint32, sig wire.Signal, duty int) error {
	can := dev.Can()
	if can.Carrier {
		if err := dev.SetCarrier(sig.Carrier); err != nil {
			return err
		}
	}
	// The device keeps the last values, so each send sets them all.
	if can.Duty {
		if duty == 0 {
			duty = DefaultDuty
		}
		if err := dev.SetDuty(duty); err != nil {
			return err
		}
	}
	if mask != 0 && can.Ports {
		if err := dev.SetPorts(mask); err != nil {
			return err
		}
	}
	clk := e.mt.h.Clock()
	if d := e.quiet.Sub(clk.Now()); d > 0 && !clock.Sleep(ctx, clk, d) {
		return ctx.Err()
	}
	for i, f := range sig.Frames {
		if err := dev.Send(f.Pulses); err != nil {
			return err
		}
		if i == len(sig.Frames)-1 {
			e.quiet = clk.Now().Add(f.Gap)
		} else if f.Gap > 0 && !clock.Sleep(ctx, clk, f.Gap) {
			return errors.New("stopped after " + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(sig.Frames)) + " frames")
		}
	}
	return nil
}
