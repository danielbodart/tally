package hid

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

const released = "buttons 0x0, stick 0 0, arrows 0 0"

// padRig is a gamepad app, and what it did last.
type padRig struct {
	module.Session
	book view.Book
	last PadState
	logs []string
	err  error
}

func (r *padRig) Set(s PadState) error { r.last = s; return r.err }

type padOf struct{ *padRig }

func (padOf) Close() error { return nil }

func newPad() *padRig {
	r := &padRig{}
	r.Session = OpenGamepad(padOf{r}, func(s string) { r.logs = append(r.logs, s) }, func(b view.Book) { r.book = b })
	return r
}

// keys gives the bits of some keys, as the surface sends them.
func (r *padRig) keys(codes ...uint16) (bits uint16) {
	n := 0
	for _, k := range r.book.Keys {
		if k.Held {
			if slices.Contains(codes, k.Code) {
				bits |= 1 << n
			}
			n++
		}
	}
	return bits
}

// held gives the gravity on a surface with its top to the right. steer turns
// it as a steering wheel, and forward turns its upper edge away, in degrees.
func held(steer, forward float64) module.Tilt {
	s, f := steer*math.Pi/180, forward*math.Pi/180
	return module.Tilt{Right: int(math.Round(-1000 * math.Cos(s) * math.Cos(f))), Up: int(math.Round(-1000 * math.Sin(s))),
		Out: int(math.Round(1000 * math.Cos(s) * math.Sin(f)))}
}

func (r *padRig) tilt(m module.Tilt) PadState { r.Input(m); return r.last }

func TestTheStick(t *testing.T) {
	r := newPad()
	if s := r.tilt(module.Tilt{}); s != (PadState{}) {
		t.Errorf("with no tilt: %+v", s)
	}
	if s := r.tilt(held(5, 40)); s != (PadState{}) {
		t.Errorf("the first position is not the centre: %+v", s)
	}
	for _, c := range []struct {
		name           string
		steer, forward float64
		x, y           int // -1, 0 or 1: the direction
	}{
		{"in the dead zone", 5 + deadZone - 0.5, 40 - deadZone + 0.5, 0, 0},
		{"right", 25, 40, 1, 0},
		{"left", -15, 40, -1, 0},
		{"forward", 5, 60, 0, -1},
		{"back", 5, 20, 0, 1},
		{"back past upright", 5, -10, 0, 1},
		{"right and forward", 25, 60, 1, -1},
	} {
		s := r.tilt(held(c.steer, c.forward))
		sign := func(v int) int { return min(max(v, -1), 1) }
		if sign(s.X) != c.x || sign(s.Y) != c.y {
			t.Errorf("%s: %d %d", c.name, s.X, s.Y)
		}
	}
	if s := r.tilt(held(5+fullTilt+1, 40-fullTilt-1)); s.X != padReach || s.Y != padReach {
		t.Errorf("full tilt: %d %d", s.X, s.Y)
	}
	// On its side, forward and back mean nothing: the last value stays.
	was := r.tilt(held(60, 60)).Y
	for _, forward := range []float64{0, 90, 180} {
		if s := r.tilt(held(85, forward)); s.Y != was || s.X != padReach {
			t.Errorf("on its side: %d %d, want y %d", s.X, s.Y, was)
		}
	}
	// A lost sensor, or a page that is left, gives the centre.
	if s := r.tilt(module.Tilt{}); s != (PadState{}) {
		t.Errorf("no tilt any more: %+v", s)
	}
	// The key sets the centre once for each press.
	m := held(30, 80)
	m.Keys = r.keys(padCentre)
	if s := r.tilt(m); s != (PadState{}) {
		t.Errorf("a new centre: %+v", s)
	}
	n := held(60, 80)
	n.Keys = m.Keys
	if s := r.tilt(n); s.X <= 0 {
		t.Errorf("the key is still down: %+v", s)
	}
	m.Keys = 0
	if s := r.tilt(m); s != (PadState{}) {
		t.Errorf("the centre did not stay: %+v", s)
	}
}

func TestTheButtons(t *testing.T) {
	r := newPad()
	button := func(code uint16) uint16 { return 1 << slices.Index(padButtons, code) }
	for _, c := range []struct {
		name  string
		codes []uint16
		touch byte
		want  PadState
	}{
		{"nothing", nil, 0, PadState{}},
		{"OK", []uint16{core.KeyOK}, 0, PadState{Buttons: button(padA)}},
		{"OK and Forward", []uint16{core.KeyOK, core.KeyForward}, 0, PadState{Buttons: button(padA) | button(padRightTrigger)}},
		{"the top is to the right", []uint16{core.KeyUp}, 0, PadState{HatX: 1}},
		{"two arrows", []uint16{core.KeyLeft, core.KeyDown}, 0, PadState{HatX: -1, HatY: -1}},
		{"against each other", []uint16{core.KeyLeft, core.KeyRight}, 0, PadState{}},
		{"a zone and OK", []uint16{core.KeyOK}, 4, PadState{Buttons: button(padA) | button(padB)}},
		{"OK and its zone", []uint16{core.KeyOK}, 3, PadState{Buttons: button(padA)}},
		{"no such zone", nil, 200, PadState{}},
	} {
		if s := r.tilt(module.Tilt{Keys: r.keys(c.codes...), Touch: c.touch}); s != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, s, c.want)
		}
	}
	if len(r.Session.(*gamepad).keys) > 16 {
		t.Error("the keys do not fit the bits of a Tilt")
	}
	if !slices.Contains(r.book.Keys, view.HardKey{Code: core.KeyPower}) {
		t.Error("Power has a function")
	}
	// The zones, as the person sees them, fill the screen.
	area := 0
	for i, it := range r.book.Pages[0].Items {
		area += it.W * it.H
		if right, down := it.Y == 0, it.X > 0; right != (i%2 == 1) || down != (i >= 2) {
			t.Errorf("the zone %s is at %d %d", it.Cap, it.X, it.Y)
		}
	}
	if area != view.BookWidth*view.BookHeight {
		t.Errorf("the zones have %d px", area)
	}
	if r.Input(module.Key{Code: core.KeyBack, Kind: module.KeyPress}) {
		t.Error("Back does not close it")
	}
	r.tilt(module.Tilt{Keys: 1, Right: -1000})
	r.err = errors.New("gone")
	r.tilt(module.Tilt{Keys: 1, Right: -1000})
	r.Close()
	if r.last != (PadState{}) || !slices.Equal(r.logs, []string{"hid: gone"}) {
		t.Errorf("the end: %+v, log %q", r.last, r.logs)
	}
}
