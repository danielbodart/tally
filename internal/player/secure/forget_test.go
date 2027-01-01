package secure

import (
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
)

type noStore struct{ key Key }

func (s noStore) Load() (*Key, error) { return &s.key, nil }
func (noStore) Save(Key) error        { return nil }

type silent chan Frame

func (silent) Send([]byte) error       { return nil }
func (s silent) Receive() <-chan Frame { return s }
func (silent) Close() error            { return nil }

// A session leaves no key in the memory: not at its end, not when another
// one takes its place, and not when nobody used it.
func TestForget(t *testing.T) {
	clk := clock.NewFake(time.Unix(0, 0))
	c := New(silent(make(chan Frame)), noStore{Key{9}}, clk, func(s string) { t.Log(s) })
	defer c.Close()
	start := func(use bool) *session {
		o := Open(Key{9})
		var up *Sender
		for _, b := range o.Frames {
			c.receive(Frame{Bytes: b, Reply: func(b []byte) error {
				if s, _, ok := o.Accepted(b); ok {
					up = s
				}
				return nil
			}})
		}
		s := c.waits[len(c.waits)-1]
		if use && c.receive(Frame{Bytes: up.Seal(exampleHello)}) == nil {
			t.Fatal("the session does not work")
		}
		return s
	}
	erased := func(s *session) bool { return s.send.key == sealKey{} && s.receive.key == sealKey{} }
	first := start(true)
	second := start(true)
	if !erased(first) || erased(second) {
		t.Error("a new session does not erase the last one")
	}
	clk.Advance(2 * silence)
	if !erased(second) || c.live != nil {
		t.Error("the end of a session does not erase it")
	}
	unused := start(false)
	third := start(false)
	for range maxWaits - 1 {
		start(false)
	}
	if !erased(unused) || erased(third) {
		t.Error("the sessions that wait are not the last ones")
	}
	clk.Advance(2 * silence)
	if !erased(third) || len(c.waits) != 0 {
		t.Error("a session that nobody used stays")
	}
}
