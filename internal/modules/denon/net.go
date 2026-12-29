package denon

// The adapter of the module: a Conn over the telnet client of
// driver/denon. It is the only file of the module that imports the
// driver. The driver logs "denon <host>: connected" and
// "denon <host>: disconnected: <why>".

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	wire "github.com/danielbodart/tally/driver/denon"
)

// client is the part of *wire.Client that the adapter uses.
type client interface {
	Events() <-chan wire.Event
	Send(ctx context.Context, cmd string) error
	Close() error
}

// Net connects to the receiver at host and port, over TCP. It returns
// at once; the client connects, and connects again with backoff, by
// itself.
func Net(host string, port int, log func(string)) Conn {
	return newLink(host, log, func(l func(string)) client {
		return wire.Dial(context.Background(), host, wire.WithPort(port), wire.WithLog(l))
	})
}

func newLink(host string, log func(string), dial func(log func(string)) client) *link {
	if log == nil {
		log = func(string) {}
	}
	l := &link{host: host, states: make(chan Status, 1), done: make(chan struct{})}
	l.states <- Status{}
	l.c = dial(log)
	go l.follow()
	return l
}

type link struct {
	host   string
	c      client
	states chan Status
	done   chan struct{}
	once   sync.Once

	mu    sync.Mutex
	state Status
}

// follow turns the client's events into statuses.
func (l *link) follow() {
	defer close(l.states)
	for e := range l.c.Events() {
		if !l.set(StatusOf(e.State)) {
			return
		}
	}
}

// StatusOf gives the status of the module from the driver's state.
func StatusOf(s wire.State) Status {
	if !s.Connected {
		return Status{}
	}
	st := Status{Online: true, Input: s.Input, HasVolume: s.HasVolume, Volume: s.Volume, HasMax: s.HasMax, Max: s.Max,
		HasMute: s.HasMute, Muted: s.Muted, SoundMode: s.SoundMode, Names: maps.Clone(s.Names)}
	if s.HasPower {
		st.Power = Standby
		if s.On {
			st.Power = On
		}
	}
	for _, in := range s.Inputs() {
		st.Inputs = append(st.Inputs, Input{Code: in.Code, Label: in.Name})
	}
	return st
}

// equal tells if two statuses are the same.
func equal(a, b Status) bool {
	return a.Online == b.Online && a.Power == b.Power && a.Input == b.Input && a.HasVolume == b.HasVolume &&
		a.Volume == b.Volume && a.HasMax == b.HasMax && a.Max == b.Max && a.HasMute == b.HasMute &&
		a.Muted == b.Muted && a.SoundMode == b.SoundMode && maps.Equal(a.Names, b.Names) && slices.Equal(a.Inputs, b.Inputs)
}

// set sends a new status. A status that the reader did not take yet
// merges into the new one. Only follow sends, so after the drain there
// is room. It is false after Close.
func (l *link) set(s Status) bool {
	select {
	case <-l.done:
		return false
	default:
	}
	l.mu.Lock()
	same := equal(s, l.state)
	l.state = s
	l.mu.Unlock()
	if same {
		return true
	}
	select {
	case <-l.states:
	default:
	}
	l.states <- s
	return true
}

func (l *link) States() <-chan Status { return l.states }

// Send writes one command.
func (l *link) Send(ctx context.Context, cmd string) error {
	err := l.c.Send(ctx, cmd)
	if errors.Is(err, wire.ErrNotConnected) {
		return errors.New("denon " + l.host + " is offline")
	}
	return err
}

// Close disconnects. States closes.
func (l *link) Close() error {
	var err error
	l.once.Do(func() {
		close(l.done)
		err = l.c.Close()
	})
	return err
}
