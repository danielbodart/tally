// Package atemtest holds the fake switchers of the atem module, for
// the tests of the wiring. They write to a testkit.Tape.
package atemtest

import (
	"context"
	"errors"
	"sync"

	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/testkit"
)

// Fade is a fake ATEM fade to black. A toggle only writes to the tape;
// the test moves the state with Set.
type Fade struct {
	mu     sync.Mutex
	host   string
	states chan atem.Status
	closed bool
	err    error
	tape   *testkit.Tape
}

// NewFade gives the Fade of one host.
func NewFade(host string, tape *testkit.Tape) *Fade {
	return &Fade{host: host, states: make(chan atem.Status), tape: tape}
}

func (f *Fade) States() <-chan atem.Status { return f.states }

// Set sends a status to the reader of States, and waits until the
// reader took it. The channel has no buffer, and Set sends the status
// two times: the reader takes the second one only after it acted on the
// first. A status that is the same as the one before must change
// nothing, as the real ATEM can send it too.
func (f *Fade) Set(s atem.Status) {
	f.states <- s
	f.states <- s
}

// Fail makes each toggle fail with msg, or succeed again with "".
func (f *Fade) Fail(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = nil
	if msg != "" {
		f.err = errors.New(msg)
	}
}

func (f *Fade) Toggle(context.Context) error {
	f.tape.Write("fade toggle " + f.host)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *Fade) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.states)
	}
	return nil
}

// Dial gives the Dial of the atem module: it opens a Fade for each
// host, writes "fade open <host>" and keeps the Fade for Of.
type Dial struct {
	mu    sync.Mutex
	tape  *testkit.Tape
	fades map[string]*Fade
}

// NewDial gives a Dial that writes to tape.
func NewDial(tape *testkit.Tape) *Dial { return &Dial{tape: tape, fades: map[string]*Fade{}} }

// Dial is the atem module's Options.Dial.
func (d *Dial) Dial(host string, _ func(string)) atem.Conn {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tape.Write("fade open " + host)
	f := NewFade(host, d.tape)
	d.fades[host] = f
	return f
}

// Of gives the Fade of a host, or nil when it is not open.
func (d *Dial) Of(host string) *Fade {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fades[host]
}
