package secure_test

import (
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
)

// onRadio gives tally with a radio and a session, and a function that seals
// the messages of the player.
func onRadio(t *testing.T) (*attacked, func(wire.Message) []byte) {
	key := secure.Key{9}
	a := newAttacked(t, &playertest.Memory{Key: &key})
	a.age = link.RadioMaxAge
	return a, a.session(t, key, fresh(1, 0))
}

func (a *attacked) ms() uint16 { return uint16(a.clk.Now().UnixMilli()) }

func (a *attacked) hello() wire.Hello {
	return wire.Hello{Version: wire.Version, First: 1, Millis: a.ms()}
}

// Somebody holds each frame from the start of a session. tally cannot see
// it, but the session must start in 1 s. The remote waits for 3 s until its
// keys go as infrared (radio_event_us in remote/src/link.zig).
func TestHeldFromTheStart(t *testing.T) {
	for _, c := range []struct {
		hello, press time.Duration
		want         int
	}{
		{0, 1500, 1}, {0, 1501, 0}, {990, 2490, 1}, {990, 2491, 0}, {1000, 1000, 0}, {2900, 4300, 0},
	} {
		a, seal := onRadio(t)
		hello, press := seal(a.hello()), seal(wire.Event{Seq: 1, Kind: wire.KeyPress, Millis: a.ms()})
		a.clk.Advance(c.hello * time.Millisecond)
		a.put("", hello)
		a.clk.Advance((c.press - c.hello) * time.Millisecond)
		a.put("", press)
		if got := a.keys(); len(got) != c.want {
			t.Errorf("the Hello after %d ms, the press after %d ms: %d act, want %d", c.hello, c.press, len(got), c.want)
		}
	}
}

// Somebody holds a click and a state of a gamepad, and lets the Hellos pass.
func TestHeldStates(t *testing.T) {
	a, seal := onRadio(t)
	a.put("", seal(a.hello()), seal(wire.Pointer{Seq: 1, Millis: a.ms()}), seal(wire.Tilt{Seq: 1, Millis: a.ms()}))
	pointer := seal(wire.Pointer{Seq: 2, Buttons: 1, Taps: 1, X: 9, Millis: a.ms()})
	tilt := seal(wire.Tilt{Seq: 2, Keys: 1, Millis: a.ms()})
	for range 2 {
		a.clk.Advance(time.Second)
		a.put("", seal(a.hello()))
	}
	a.outs = nil
	a.put("", pointer, tilt)
	if len(a.outs) != 0 {
		t.Errorf("states of 2 s before act: %+v", a.outs)
	}
	a.put("", seal(wire.Pointer{Seq: 3, Taps: 1, X: 10, Millis: a.ms()}))
	if len(a.outs) != 1 || a.outs[0] != (link.Pointer{X: 1}) {
		t.Errorf("a late state is not where the next one starts: %+v", a.outs)
	}
}

// Each frame that tells of a release gets lost, and the Hellos arrive.
func TestLostRelease(t *testing.T) {
	a, seal := onRadio(t)
	a.put("", seal(a.hello()), seal(wire.Pointer{Seq: 1, Millis: a.ms()}))
	state := func(seq uint16) {
		a.put("", seal(wire.Pointer{Seq: seq, Buttons: 1, Millis: a.ms()}), seal(wire.Tilt{Seq: seq, Keys: 1, Millis: a.ms()}))
	}
	down := func() (pointer, tilt bool) {
		for _, o := range a.outs {
			switch o := o.(type) {
			case link.Pointer:
				pointer = o.Buttons != 0
			case link.Tilt:
				tilt = o.Keys != 0
			}
		}
		return
	}
	seq := uint16(1)
	second := func(held bool) {
		seq++
		if held {
			state(seq)
		}
		a.clk.Advance(time.Second)
		a.put("", seal(a.hello()))
	}
	for range 10 { // a button that a person holds stays down
		second(true)
		if p, k := down(); !p || !k {
			t.Fatalf("a held button is down %v, a held key %v", p, k)
		}
	}
	for range 4 {
		second(false)
	}
	if p, k := down(); p || k {
		t.Errorf("after 4 s with no state, the button is down %v, the key %v", p, k)
	}
	second(true)
	if p, k := down(); !p || !k {
		t.Errorf("the states come again: the button is down %v, the key %v", p, k)
	}
}
