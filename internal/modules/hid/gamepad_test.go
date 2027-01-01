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

const released = "buttons 0x0, stick 0 0, thumb 0 0, arrows 0 0"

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

// held gives the gravity on a surface. lean turns it to the right, and
// forward turns its top away, in degrees: 0 is upright, and 90 is flat with
// the screen up.
func held(lean, forward float64) module.Tilt {
	l, f := lean*math.Pi/180, forward*math.Pi/180
	return module.Tilt{Right: int(math.Round(-1000 * math.Sin(l))), Up: int(math.Round(1000 * math.Cos(l) * math.Cos(f))),
		Out: int(math.Round(1000 * math.Cos(l) * math.Sin(f)))}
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
		name          string
		lean, forward float64
		x, y          int // -1, 0 or 1: the direction
	}{
		{"in the dead zone", 5 + deadZone - 0.5, 40 - deadZone + 0.5, 0, 0},
		{"right", 25, 40, 1, 0},
		{"left", -15, 40, -1, 0},
		{"forward", 5, 60, 0, -1},
		{"back", 5, 20, 0, 1},
		{"back past upright", 5, -10, 0, 1},
		{"right and forward", 25, 60, 1, -1},
	} {
		s := r.tilt(held(c.lean, c.forward))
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

// The same movement of the hand gives the same stick, however a person holds
// the surface when it sets the centre.
func TestTheStickAtEachCentre(t *testing.T) {
	for _, centre := range [][2]float64{{0, 0}, {0, 45}, {0, 90}, {0, 120}, {15, 50}, {-20, 70}} {
		r := newPad()
		r.tilt(held(centre[0], centre[1]))
		for _, c := range []struct{ lean, forward float64 }{{20, 0}, {-20, 0}, {0, 20}, {0, -20}, {15, 15}} {
			s := r.tilt(held(centre[0]+c.lean, centre[1]+c.forward))
			if x, y := stick(c.lean), -stick(c.forward); math.Abs(float64(s.X-x)) > 100 || math.Abs(float64(s.Y-y)) > 100 {
				t.Errorf("centre %v, %+v: %d %d, want %d %d", centre, c, s.X, s.Y, x, y)
			}
		}
	}
}

func TestTheButtons(t *testing.T) {
	r := newPad()
	button := func(code uint16) uint16 { return 1 << slices.Index(padButtons, code) }
	for _, c := range []struct {
		name  string
		codes []uint16
		x, y  int // the finger, or 0 0
		want  PadState
	}{
		{"nothing", nil, 0, 0, PadState{}},
		{"OK", []uint16{core.KeyOK}, 0, 0, PadState{Buttons: button(padA)}},
		{"OK and Forward", []uint16{core.KeyOK, core.KeyForward}, 0, 0, PadState{Buttons: button(padA) | button(padRightTrigger)}},
		{"an arrow", []uint16{core.KeyUp}, 0, 0, PadState{HatY: -1}},
		{"two arrows", []uint16{core.KeyLeft, core.KeyDown}, 0, 0, PadState{HatX: -1, HatY: 1}},
		{"against each other", []uint16{core.KeyLeft, core.KeyRight}, 0, 0, PadState{}},
		{"a round button and OK", []uint16{core.KeyOK}, 185, 265, PadState{Buttons: button(padA) | button(padB)}},
		{"OK and its round button", []uint16{core.KeyOK}, 120, 319, PadState{Buttons: button(padA)}},
		{"beside all", nil, 2, 2, PadState{}},
	} {
		if s := r.tilt(module.Tilt{Keys: r.keys(c.codes...), Finger: c.x != 0, X: c.x, Y: c.y}); s != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, s, c.want)
		}
		r.tilt(module.Tilt{})
	}
	if len(r.Session.(*gamepad).keys) > 16 {
		t.Error("the keys do not fit the bits of a Tilt")
	}
	if !slices.Contains(r.book.Keys, view.HardKey{Code: core.KeyPower}) {
		t.Error("Power has a function")
	}
	for i, a := range r.book.Pages[0].Items {
		if a.X < 0 || a.Y < 0 || a.X+a.W > view.BookWidth || a.Y+a.H > view.BookHeight {
			t.Errorf("item %d is not on the screen: %+v", i, a)
		}
		for _, b := range r.book.Pages[0].Items[i+1:] {
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				t.Errorf("%+v is over %+v", a, b)
			}
		}
	}
	if r.Input(module.Key{Code: core.KeyBack, Kind: module.KeyPress}) {
		t.Error("Back does not close it")
	}
	r.tilt(module.Tilt{Keys: 1, Up: 1000})
	r.err = errors.New("gone")
	r.tilt(module.Tilt{Keys: 1, Up: 1000})
	r.Close()
	if r.last != (PadState{}) || !slices.Equal(r.logs, []string{"hid: gone"}) {
		t.Errorf("the end: %+v, log %q", r.last, r.logs)
	}
}

// The stick under the thumb goes in each direction, and the finger stays on
// what it came down on.
func TestTheThumb(t *testing.T) {
	r := newPad()
	at := func(x, y int) PadState { return r.tilt(module.Tilt{Finger: true, X: x, Y: y}) }
	sticks := func() module.Sticks { return r.Session.(module.Gamepad).Sticks() }
	if s := at(thumbX+2, thumbY-2); s != (PadState{}) {
		t.Errorf("in the middle: %+v", s)
	}
	half := at(thumbX+25, thumbY)
	if half.RX < padReach*4/10 || half.RX > padReach*6/10 || half.RY != 0 {
		t.Errorf("half way to the right: %+v", half)
	}
	if s := at(thumbX-40, thumbY-40); s.RX != s.RY || s.RX > -padReach*6/10 || s.Buttons != 0 {
		t.Errorf("up and left: %+v", s)
	}
	// Far past the edge, over the buttons: the stick is at its end.
	if s := at(thumbX, view.BookHeight-1); s != (PadState{RY: padReach}) {
		t.Errorf("past the edge: %+v", s)
	}
	if s := sticks(); s.ThumbY != 1 || s.Lit != 0 {
		t.Errorf("it shows %+v", s)
	}
	if s := r.tilt(module.Tilt{}); s != (PadState{}) || sticks() != (module.Sticks{}) {
		t.Errorf("no finger: %+v, %+v", s, sticks())
	}
	for i, c := range padCaps { // one thumb goes from button to button
		if s := at(c.x+5, c.y-5); s != (PadState{Buttons: 1 << slices.Index(padButtons, c.button)}) || sticks().Lit != byte(i+1) {
			t.Errorf("%s: %+v, %+v", c.cap, s, sticks())
		}
	}
	if s := at(thumbX, thumbY); s.RX != 0 || s.RY != 0 || s.Buttons == 0 {
		t.Errorf("from the buttons to the stick: %+v", s)
	}
}
