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

const released = "buttons 0x0, stick 0 0, right 0 0, arrows 0 0"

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

// held gives the gravity on a surface with its top to the left. lean puts
// the right hand down, and forward turns the upper edge away, in degrees:
// 0 is upright, and 90 is flat with the screen up.
func held(lean, forward float64) module.Tilt {
	l, f := lean*math.Pi/180, forward*math.Pi/180
	return module.Tilt{Up: int(math.Round(1000 * math.Sin(l))), Right: int(math.Round(1000 * math.Cos(l) * math.Cos(f))),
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
		if sign(s.RX) != leanSign*c.x || sign(s.RY) != -forwardSign*c.y {
			t.Errorf("%s: %d %d", c.name, s.RX, s.RY)
		}
	}
	if s := r.tilt(held(5+fullTilt+1, 40-fullTilt-1)); s.RX != leanSign*padReach || s.RY != -forwardSign*padReach {
		t.Errorf("full tilt: %d %d", s.RX, s.RY)
	}
	// On its side, forward and back mean nothing: the last value stays.
	was := r.tilt(held(60, 60)).RY
	for _, forward := range []float64{0, 90, 180} {
		if s := r.tilt(held(85, forward)); s.RY != was || s.RX != leanSign*padReach {
			t.Errorf("on its side: %d %d, want y %d", s.RX, s.RY, was)
		}
	}
	// A lost sensor, or a page that is left, gives the centre.
	if s := r.tilt(module.Tilt{}); s != (PadState{}) {
		t.Errorf("no tilt any more: %+v", s)
	}
	// A tap on the help sets the centre, once for each tap.
	m := held(30, 80)
	m.Fingers[1] = module.Finger{Down: true, X: 10, Y: hintsAt + 10}
	if s := r.tilt(m); s != (PadState{}) {
		t.Errorf("a new centre: %+v", s)
	}
	n := held(60, 80)
	n.Fingers[1] = module.Finger{Down: true, X: m.Fingers[1].X, Y: m.Fingers[1].Y}
	if s := r.tilt(n); s.RX*leanSign <= 0 {
		t.Errorf("the finger is still down: %+v", s)
	}
	m.Fingers[1] = module.Finger{}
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
			if x, y := leanSign*stick(c.lean), forwardSign*stick(c.forward); math.Abs(float64(s.RX-x)) > 100 || math.Abs(float64(s.RY-y)) > 100 {
				t.Errorf("centre %v, %+v: %d %d, want %d %d", centre, c, s.RX, s.RY, x, y)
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
		{"OK and Forward", []uint16{core.KeyOK, core.KeyForward}, 0, 0, PadState{Buttons: button(padA) | button(padLeftTrigger)}},
		{"Green and OK", []uint16{core.KeyGreen, core.KeyOK}, 0, 0, PadState{Buttons: button(padA)}},
		{"two colours", []uint16{core.KeyYellow, core.KeyRed}, 0, 0, PadState{Buttons: button(padY) | button(padB)}},
		{"Menu", []uint16{core.KeyMenu}, 0, 0, PadState{Buttons: button(padStart)}},
		{"the top is to the left", []uint16{core.KeyUp}, 0, 0, PadState{HatX: -1}},
		{"two arrows", []uint16{core.KeyLeft, core.KeyDown}, 0, 0, PadState{HatX: 1, HatY: 1}},
		{"against each other", []uint16{core.KeyLeft, core.KeyRight}, 0, 0, PadState{}},
		{"Home", []uint16{core.KeyHome}, 0, 0, PadState{Buttons: button(padMode)}},
		{"the help", nil, 2, 250, PadState{}},
		{"X on the screen", nil, 230, 300, PadState{Buttons: button(padX)}},
		{"B on the screen", nil, 2, 300, PadState{Buttons: button(padB)}},
	} {
		if s := r.tilt(module.Tilt{Keys: r.keys(c.codes...), Fingers: one(c.x != 0, c.x, c.y)}); s != c.want {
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

// The stick under the thumb goes in each direction, as the person sees it,
// and the knob is under the finger.
func TestTheThumb(t *testing.T) {
	r := newPad()
	const mid = stickSize / 2
	at := func(x, y int) PadState { // as the person sees it, from the middle
		return r.tilt(module.Tilt{Fingers: one(true, view.BookWidth-mid-y, mid+x)})
	}
	sticks := func() module.Sticks { return r.Session.(module.Gamepad).Sticks() }
	if s := at(3, -3); s != (PadState{}) {
		t.Errorf("in the middle: %+v", s)
	}
	if s := at(43, 0); s.X < padReach*4/10 || s.X > padReach*6/10 || s.Y != 0 {
		t.Errorf("half way to the right: %+v", s)
	}
	if s := at(-50, -50); s.X != s.Y || s.X > -padReach*6/10 {
		t.Errorf("up and left: %+v", s)
	}
	buzz := func(want int, where string) {
		t.Helper()
		g := r.Session.(module.Gamepad)
		if n := g.Buzz(); n != want || g.Buzz() != 0 {
			t.Errorf("%s: %d pulses, not %d", where, n, want)
		}
	}
	buzz(0, "in the circle")
	// Past the circle the stick is at its end, up to the edge of the square.
	if s := at(90, 0); s != (PadState{X: padReach}) {
		t.Errorf("past the circle: %+v", s)
	}
	buzz(1, "past the circle")
	if s := sticks(); s.ThumbX != 0 || s.ThumbY != 1 {
		t.Errorf("right is not down on the screen: %+v", s)
	}
	at(78, 0)
	at(82, 0)
	buzz(0, "a finger that rests on the circle")
	at(104, 0)
	buzz(2, "near the edge")
	if s := at(130, 0); s != (PadState{}) {
		t.Errorf("out of the square: %+v", s)
	}
	buzz(0, "out of the square")
	if s := at(0, -107); s != (PadState{Y: -padReach}) {
		t.Errorf("back at the upper edge: %+v", s)
	}
	if s := sticks(); s.ThumbX != 1 || s.ThumbY != 0 {
		t.Errorf("up is not right on the screen: %+v", s)
	}
	if s := r.tilt(module.Tilt{}); s != (PadState{}) || sticks() != (module.Sticks{}) {
		t.Errorf("no finger: %+v, %+v", s, sticks())
	}
	at(0, 104)
	buzz(2, "a new finger at the edge")
	r.tilt(module.Tilt{})
	at(150, 0) // it came down beside the stick
	if s := at(0, 60); s != (PadState{}) {
		t.Errorf("from the help to the stick: %+v", s)
	}
	for i, c := range padCaps {
		if r.tilt(module.Tilt{Keys: r.keys(c.code)}); sticks().Lit != byte(i+1) {
			t.Errorf("%s: %+v", c.cap, sticks())
		}
	}
}

func one(down bool, x, y int) [2]module.Finger {
	return [2]module.Finger{{Down: down, X: x, Y: y}}
}

// A thumb stays on the stick while another finger presses a letter, in each
// order, and a lift of one does nothing to the other.
func TestTwoFingers(t *testing.T) {
	r := newPad()
	right := module.Finger{Down: true, X: view.BookWidth - stickSize/2, Y: stickSize - 5}
	a, none := module.Finger{Down: true, X: view.BookWidth - 1 - capHigh*5/2, Y: view.BookHeight - 5}, module.Finger{}
	for _, c := range []struct {
		one, two module.Finger
		want     PadState
	}{
		{right, none, PadState{X: padReach}},
		{right, a, PadState{X: padReach, Buttons: 1}},
		{none, a, PadState{Buttons: 1}},
		{right, a, PadState{X: padReach, Buttons: 1}},
		{right, right, PadState{X: padReach}},
		{none, none, PadState{}},
	} {
		if c.two == right {
			r.tilt(module.Tilt{Fingers: [2]module.Finger{right}})
		}
		if s := r.tilt(module.Tilt{Fingers: [2]module.Finger{c.one, c.two}}); s != c.want {
			t.Errorf("%+v: %+v", c, s)
		}
	}
}
