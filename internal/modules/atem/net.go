package atem

// The adapter of the module: a Conn over the ATEM client of
// internal/driver/atem, on UDP. It is the only file of the module that
// imports the driver. It logs "atem <host>: connected" and
// "atem <host>: disconnected". Port of src/atem.ts.

import (
	"context"
	"errors"
	"sync"

	wire "github.com/danielbodart/tally/internal/driver/atem"
)

// client is the part of *wire.Client that the fade uses.
type client interface {
	Events() <-chan wire.Event
	Send(ctx context.Context, cmds ...wire.Command) error
	Close() error
}

// Net connects to the switcher at host, over UDP. It returns at once;
// the client connects, and connects again with backoff, by itself.
func Net(host string, log func(string)) Conn {
	return newFade(host, log, func(l func(string)) client {
		return wire.Dial(context.Background(), host, wire.WithLog(l))
	})
}

func newFade(host string, log func(string), dial func(log func(string)) client) *fade {
	if log == nil {
		log = func(string) {}
	}
	first := Status{State: Offline}
	f := &fade{host: host, log: log, states: make(chan Status, 1), done: make(chan struct{}),
		state: first}
	f.states <- first
	f.c = dial(func(msg string) { log("atem " + host + ": " + msg) })
	go f.follow()
	return f
}

type fade struct {
	host   string
	log    func(string)
	c      client
	states chan Status
	done   chan struct{}
	once   sync.Once

	mu    sync.Mutex
	state Status
}

// follow turns the client's events into states, as src/atem.ts did:
// offline until the switcher sent its whole state, then the fade to
// black of mix effect 1.
func (f *fade) follow() {
	defer close(f.states)
	connected := false
	for e := range f.c.Events() {
		switch e.Kind {
		case wire.Connected:
			connected = true
			f.log("atem " + f.host + ": connected")
		case wire.Disconnected:
			connected = false
			f.log("atem " + f.host + ": disconnected")
		}
		if !f.set(StatusOf(connected, e.State)) {
			return
		}
	}
}

// StatusOf gives the fade status of mix effect 1. The frames are only set
// while a fade runs.
func StatusOf(connected bool, s wire.State) Status {
	ftb := s.FadeToBlack[0]
	switch {
	case !connected || !ftb.Known:
		return Status{State: Offline}
	case ftb.InTransition:
		return Status{State: Transition, Remaining: int(ftb.FramesRemaining), Rate: int(ftb.Rate)}
	case ftb.FullyBlack:
		return Status{State: Black}
	}
	return Status{State: Live}
}

// set sends a new status. A status that the reader did not take yet
// merges into the new one, so the frames of a fade never queue. Only
// follow sends, so after the drain there is room. It is false after
// Close.
func (f *fade) set(s Status) bool {
	select {
	case <-f.done:
		return false
	default:
	}
	f.mu.Lock()
	same := s == f.state
	f.state = s
	f.mu.Unlock()
	if same {
		return true
	}
	select {
	case <-f.states:
	default:
	}
	f.states <- s
	return true
}

func (f *fade) States() <-chan Status { return f.states }

// Toggle starts an auto fade on mix effect 1, and waits until the
// switcher has it.
func (f *fade) Toggle(ctx context.Context) error {
	f.mu.Lock()
	offline := f.state.State == Offline
	f.mu.Unlock()
	if offline {
		return errors.New("atem " + f.host + " is offline")
	}
	return f.c.Send(ctx, wire.FadeAuto(0))
}

// Close disconnects. States closes.
func (f *fade) Close() error {
	var err error
	f.once.Do(func() {
		close(f.done)
		err = f.c.Close()
	})
	return err
}
