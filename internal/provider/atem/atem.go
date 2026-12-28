// Package atem is the Fade of package provider over the ATEM client in
// internal/atem: the fade to black state of mix effect 1, and its toggle.
// It logs "atem <host>: connected" and "atem <host>: disconnected".
// Port of src/atem.ts.
package atem

import (
	"context"
	"errors"
	"sync"

	"github.com/danielbodart/tally/internal/atem"
	"github.com/danielbodart/tally/internal/provider"
)

// client is the part of *atem.Client that the fade uses.
type client interface {
	Events() <-chan atem.Event
	Send(ctx context.Context, cmds ...atem.Command) error
	Close() error
}

// New connects to the switcher at host. It returns at once; the client
// connects, and connects again, by itself.
func New(host string, log func(string)) provider.Fade {
	return newFade(host, log, func(l func(string)) client {
		return atem.Dial(context.Background(), host, atem.WithLog(l))
	})
}

func newFade(host string, log func(string), dial func(log func(string)) client) *fade {
	if log == nil {
		log = func(string) {}
	}
	first := provider.FadeStatus{State: provider.FadeOffline}
	f := &fade{host: host, log: log, states: make(chan provider.FadeStatus, 1), done: make(chan struct{}),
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
	states chan provider.FadeStatus
	done   chan struct{}
	once   sync.Once

	mu    sync.Mutex
	state provider.FadeStatus
}

// follow turns the client's events into states, as src/atem.ts did:
// offline until the switcher sent its whole state, then the fade to
// black of mix effect 1.
func (f *fade) follow() {
	defer close(f.states)
	connected := false
	for e := range f.c.Events() {
		switch e.Kind {
		case atem.Connected:
			connected = true
			f.log("atem " + f.host + ": connected")
		case atem.Disconnected:
			connected = false
			f.log("atem " + f.host + ": disconnected")
		}
		if !f.set(State(connected, e.State)) {
			return
		}
	}
}

// State gives the fade status of mix effect 1. The frames are only set
// while a fade runs.
func State(connected bool, s atem.State) provider.FadeStatus {
	ftb := s.FadeToBlack[0]
	switch {
	case !connected || !ftb.Known:
		return provider.FadeStatus{State: provider.FadeOffline}
	case ftb.InTransition:
		return provider.FadeStatus{State: provider.FadeTransition, Remaining: int(ftb.FramesRemaining), Rate: int(ftb.Rate)}
	case ftb.FullyBlack:
		return provider.FadeStatus{State: provider.FadeBlack}
	}
	return provider.FadeStatus{State: provider.FadeLive}
}

// set sends a new status. A status that the reader did not take yet
// merges into the new one, so the frames of a fade never queue. Only
// follow sends, so after the drain there is room. It is false after
// Close.
func (f *fade) set(s provider.FadeStatus) bool {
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

func (f *fade) States() <-chan provider.FadeStatus { return f.states }

// Toggle starts an auto fade on mix effect 1, and waits until the
// switcher has it.
func (f *fade) Toggle(ctx context.Context) error {
	f.mu.Lock()
	offline := f.state.State == provider.FadeOffline
	f.mu.Unlock()
	if offline {
		return errors.New("atem " + f.host + " is offline")
	}
	return f.c.Send(ctx, atem.FadeAuto(0))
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
