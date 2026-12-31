package secure_test

import (
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/internal/player/wire/frozen"
)

// hand is a carrier with the frames given by hand.
type hand struct {
	in   chan secure.Frame
	sent [][]byte
	age  time.Duration
}

func (h *hand) Send(b []byte) error          { h.sent = append(h.sent, b); return nil }
func (h *hand) Receive() <-chan secure.Frame { return h.in }
func (h *hand) Close() error                 { return nil }
func (h *hand) MaxAge() time.Duration        { return h.age }

// attacked is tally with a session, and what somebody can do to its frames.
type attacked struct {
	*hand
	clk  *clock.Fake
	c    *secure.Carrier
	outs []link.Output
	logs []string
}

func newAttacked(t *testing.T, store secure.Store) *attacked {
	a := &attacked{hand: &hand{in: make(chan secure.Frame), age: link.MaxAge}, clk: clock.NewFake(time.Unix(0, 0))}
	a.c = secure.New(a.hand, store, a.clk, func(s string) { a.logs = append(a.logs, s) })
	s := link.New(a.c, a.clk, 1, func(o link.Output) { a.outs = append(a.outs, o) })
	done := make(chan struct{})
	go func() { defer close(done); s.Run(t.Context()) }()
	t.Cleanup(func() { <-done })
	return a
}

// put gives frames to tally, and what it answers.
func (a *attacked) put(cable string, frames ...[]byte) [][]byte {
	a.sent = nil
	for _, b := range append(frames, nil) { // it takes the last one when it is done with the others
		a.in <- secure.Frame{Bytes: b, Cable: cable, Reply: a.Send}
	}
	return a.sent
}

// open gives the start value of a player.
func fresh(starts, opens uint32) (b [16]byte) {
	binary.LittleEndian.PutUint64(b[:], uint64(starts)<<32|uint64(opens))
	b[8] = wire.Version
	return b
}

func (a *attacked) session(t *testing.T, key secure.Key, f [16]byte) func(wire.Message) []byte {
	t.Helper()
	sent := a.put("", secure.Open(key, f))
	if len(sent) != 1 {
		t.Fatalf("answers % x, log %q", sent, a.logs)
	}
	up, _, ok := secure.Accepted(key, f, sent[0])
	if !ok {
		t.Fatal("no session")
	}
	return func(m wire.Message) []byte { return up.Seal(wire.Encode(7, m)) }
}

func (a *attacked) keys() (codes []uint16) {
	for _, o := range a.outs {
		if e, ok := o.(link.Event); ok {
			codes = append(codes, e.Code)
		}
	}
	a.outs = nil
	return codes
}

// Somebody blocks the frames of five presses, and sends them later.
func TestHeldFrames(t *testing.T) {
	key := secure.Key{9}
	for _, c := range []struct {
		held time.Duration
		want int
	}{{100 * time.Millisecond, 5}, {600 * time.Millisecond, 0}, {2900 * time.Millisecond, 0}, {3 * time.Hour, 0}} {
		for _, first := range []bool{true, false} { // the first Hello of the session arrives, or it is held too
			a := newAttacked(t, &playertest.Memory{Key: &key})
			seal := a.session(t, key, fresh(1, 0))
			hello := func(first byte) []byte {
				return seal(wire.Hello{Version: wire.Version, First: first, Millis: uint16(a.clk.Now().UnixMilli())})
			}
			held := [][]byte{hello(1)}
			if first {
				a.put("", held...)
				held = nil
			}
			for i := range byte(5) {
				held = append(held, seal(wire.Event{Seq: i + 1, Kind: wire.KeyPress, Code: uint16(i), Millis: uint16(a.clk.Now().UnixMilli())}), hello(i+2))
			}
			a.clk.Advance(c.held)
			a.put("", held...)
			want := c.want
			if !first && c.held < time.Second {
				want = 5 // tally cannot know it, but a new session must start in 1 s
			}
			if got := a.keys(); len(got) != want {
				t.Errorf("held for %v, first %v: %v act, want %d", c.held, first, got, want)
			}
		}
	}
}

// The clocks of the two sides have not the same speed, and frames take a
// time that changes: each press acts.
func TestClocksDrift(t *testing.T) {
	key := secure.Key{9}
	for _, ppm := range []int64{-300, 300} {
		a := newAttacked(t, &playertest.Memory{Key: &key})
		seal := a.session(t, key, fresh(1, 0))
		millis := func() uint16 { ms := a.clk.Now().UnixMilli(); return uint16(ms + ms*ppm/1e6) }
		count := 0
		for i := range 4 * 3600 {
			a.put("", seal(wire.Hello{Version: wire.Version, First: byte(count%255 + 1), Millis: millis()}))
			if i%60 == 0 {
				b := seal(wire.Event{Seq: byte(count%255 + 1), Kind: wire.KeyPress, Millis: millis()})
				a.clk.Advance(100 * time.Millisecond)
				a.put("", b)
				count++
			}
			a.clk.Advance(time.Second)
		}
		if got := len(a.keys()); got != count {
			t.Errorf("%d ppm: %d of %d presses act", ppm, got, count)
		}
	}
}

// Wrong Opens on the cable: a player gets a new key only once a minute, for
// ten seconds, and nobody else gets the same one.
func TestNewKeys(t *testing.T) {
	a := newAttacked(t, &playertest.Memory{})
	wrong := secure.Open(secure.Key{}, fresh(0, 0))
	keys := map[string]time.Duration{}
	for at := time.Duration(0); at < 3*time.Minute; at += 200 * time.Millisecond {
		if sent := a.put("the spy", wrong); len(sent) > 0 {
			if at%time.Minute >= 10*time.Second {
				t.Fatalf("a key after %v", at)
			}
			keys[string(sent[0])] = at
		}
		if sent := a.put("the remote", wrong); len(sent) > 0 {
			t.Fatalf("two players get a key at %v", at)
		}
		if sent := a.put("", wrong); len(sent) > 0 {
			t.Fatal("a radio gets a key")
		}
		a.clk.Advance(200 * time.Millisecond)
	}
	if len(keys) != 3 {
		t.Errorf("%d keys in 3 minutes", len(keys))
	}
	// The key of one player does not work for another one, nor too late.
	a.clk.Advance(time.Minute)
	key, ok := secure.Paired(a.put("the remote", wrong)[0])
	right := secure.Open(key, fresh(1, 0))
	if sent := a.put("the spy", right); !ok || len(sent) > 0 {
		t.Error("another player uses the key")
	}
	if sent := a.put("the remote", right); len(sent) != 1 {
		t.Error("the player cannot use its key")
	}
}

// A file that tally cannot write gives one line, whatever comes.
func TestLogIsBounded(t *testing.T) {
	a := newAttacked(t, &playertest.Memory{Fail: fmt.Errorf("no space")})
	a.logs = nil
	for i := range uint32(500) {
		key, ok := secure.Paired(append(a.put("x", secure.Open(secure.Key{}, fresh(0, 0))), nil)[0])
		if ok {
			a.put("x", secure.Open(key, fresh(1, i)))
		}
		a.clk.Advance(time.Second)
	}
	if len(a.logs) != 1 {
		t.Errorf("log %q", a.logs)
	}
}

// The remote has an old copy of its file: its count of the starts goes
// back. The cable gives a new key, and a radio only tells it.
func TestCountGoesBack(t *testing.T) {
	key := secure.Key{9}
	store := &playertest.Memory{Key: &key}
	a := newAttacked(t, store)
	a.session(t, key, fresh(9, 0))
	for i := range uint32(20) {
		if sent := a.put("", secure.Open(key, fresh(3, i))); len(sent) > 0 {
			t.Fatal("an answer to an old count")
		}
	}
	if len(a.logs) != 1 {
		t.Errorf("log %q", a.logs)
	}
	sent := a.put("x", secure.Open(key, fresh(3, 20)))
	if got, ok := secure.Paired(slices.Concat(sent...)); !ok || got == key {
		t.Errorf("no new key: % x", sent)
	}
}

// A player with another version gets a session, but only for an update.
func TestOtherVersion(t *testing.T) {
	key := secure.Key{9}
	a := newAttacked(t, &playertest.Memory{Key: &key})
	f := fresh(1, 0)
	f[8]++
	send := a.session(t, key, f)
	for range 3 {
		if sent := a.put("", send(wire.Hello{Version: wire.Version}), send(wire.Event{Seq: 1, Kind: wire.KeyPress, Code: 1})); len(sent) > 0 || len(a.outs) > 0 {
			t.Errorf("answers % x, outputs %+v", sent, a.outs)
		}
	}
	if err := a.c.Send(wire.Encode(1, wire.Ack{Next: 1})); err == nil || len(a.sent) > 0 {
		t.Error("a message of this version goes")
	}
	if err := a.c.Send(frozen.Offer{}.Encode()); err != nil || len(a.sent) != 1 {
		t.Errorf("no message for an update goes: %v", err)
	}
	if len(a.logs) != 1 {
		t.Errorf("log %q", a.logs)
	}
	// The program of this version comes, in a new session.
	send = a.session(t, key, fresh(2, 0))
	a.put("", send(wire.Hello{Version: wire.Version}))
	if len(a.outs) != 1 {
		t.Errorf("outputs %+v", a.outs)
	}
}

// Somebody holds all frames, and lets them go slower than they came. So
// the session lives, and each frame is later than the last one.
func TestDrip(t *testing.T) {
	key := secure.Key{9}
	a := newAttacked(t, &playertest.Memory{Key: &key})
	seal := a.session(t, key, fresh(1, 0))
	for i := range 60 {
		millis := uint16(i * 1000)
		a.put("", seal(wire.Hello{Version: wire.Version, First: byte(i + 1), Millis: millis}),
			seal(wire.Event{Seq: byte(i + 1), Kind: wire.KeyPress, Code: uint16(i), Millis: millis}))
		a.clk.Advance(2900 * time.Millisecond)
	}
	if got := a.keys(); len(got) != 1 {
		t.Errorf("%v act, want only the first", got)
	}
}
