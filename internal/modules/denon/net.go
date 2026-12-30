package denon

// The adapter of the module: a Conn over the telnet client of
// driver/denon. It is the only file of the module that imports the
// driver. The driver logs "denon <host>: connected" and
// "denon <host>: disconnected: <why>".

import (
	"context"
	"errors"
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
func Net(host string, port int, log func(string)) Conn { return netWith(host, port, log) }

// netWith is Net with more options of the driver, such as a fake clock
// for the tests.
func netWith(host string, port int, log func(string), opts ...wire.Option) Conn {
	opts = append([]wire.Option{wire.WithPort(port)}, opts...)
	return newLink(host, log, func(l func(string)) client {
		return wire.Dial(context.Background(), host, append(opts, wire.WithLog(l))...)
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
}

// follow turns the client's events into statuses. Each event with a
// value of the receiver sends the status, also when it is the same as
// the last one: the receiver's value then corrects a change that an
// action showed and the receiver did not make. A line that the driver
// does not parse sends nothing.
func (l *link) follow() {
	defer close(l.states)
	for e := range l.c.Events() {
		if _, other := e.Message.(wire.Other); e.Kind == wire.Received && other {
			continue
		}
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
		HasMute: s.HasMute, Muted: s.Muted, SoundMode: s.SoundMode, Names: names(s)}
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

// names gives the name of each input that the receiver told of, by
// code: the name from SSFUN, else the fixed name of the driver.
func names(s wire.State) map[string]string {
	out := make(map[string]string, len(s.Used)+len(s.Names))
	for c := range s.Names {
		out[c] = s.Name(c)
	}
	for c := range s.Used {
		out[c] = s.Name(c)
	}
	return out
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
