package hid

import (
	"math"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// PadState is all of a gamepad. The zero value has no button down and the
// sticks in the centre.
type PadState struct {
	Buttons    uint16 // the ones that are down: a bit is the index in padButtons
	X, Y       int    // the left stick, from -padReach to padReach: right and down are above 0
	RX, RY     int    // the right stick
	HatX, HatY int    // the arrows: -1, 0 or 1, and right and down are above 0
}

const padReach = 32767

// The buttons, by their Linux codes. A, B, X and Y have the places of an
// Xbox gamepad: A is the lowest one. The kernel also has the names NORTH for
// X and WEST for Y. That is the wrong way round for these places, but the
// driver of the Xbox gamepad and SDL both use the codes as here.
const (
	padA            uint16 = 0x130
	padB            uint16 = 0x131
	padX            uint16 = 0x133
	padY            uint16 = 0x134
	padLeft         uint16 = 0x136 // the shoulder buttons
	padRight        uint16 = 0x137
	padLeftTrigger  uint16 = 0x138
	padRightTrigger uint16 = 0x139
	padSelect       uint16 = 0x13a
	padStart        uint16 = 0x13b
	padMode         uint16 = 0x13c // the button with the logo
)

var padButtons = []uint16{padA, padB, padX, padY, padLeft, padRight,
	padLeftTrigger, padRightTrigger, padSelect, padStart, padMode}

// The stick of the gamepad, from how a person holds the surface.
const (
	fullTilt = 35.0 // degrees from the centre to the end of the stick
	deadZone = 3.0  // degrees round the centre that do nothing
	// curve makes small tilts smaller, so that a person can aim: the part of
	// the way to the end has this power. 1 is a straight line.
	curve = 1.4
	// Change a sign here if a direction is the wrong way round.
	leanSign    = +1 // the surface leans to the right: the stick goes to the right
	forwardSign = -1 // the top goes away from the person: the stick goes up
	// leastPull is the part of the gravity, in 1/1000, that forward and back
	// need. With less, the surface is on its side, and the last value stays.
	leastPull = 300
)

// A person holds the surface upright in one hand, as a remote, at any angle
// that is comfortable. The thumb has the arrows and OK.
var padArrows = []struct {
	code uint16
	x, y int
}{{core.KeyUp, 0, -1}, {core.KeyDown, 0, 1}, {core.KeyLeft, -1, 0}, {core.KeyRight, 1, 0}}

// padKeys are the other keys. OK is in the middle of the arrows. The rest
// are above the screen: a row with Rewind, Play and Forward, and below it a
// row with Record, Pause and Stop.
var padKeys = []struct{ code, button uint16 }{
	{core.KeyOK, padA},
	{core.KeyRewind, padLeftTrigger}, {core.KeyForward, padRightTrigger},
	{core.KeyRecord, padLeft}, {core.KeyStop, padRight},
	{core.KeyPause, padSelect}, {core.KeyPlay, padStart},
	{core.KeyGuide, padMode},
}

// padCentre makes the position of now the centre.
const padCentre = core.KeyMenu

// padCaps are the round buttons on the screen, with the places and the
// colours of an Xbox gamepad. x and y are the middle of each one.
var padCaps = []struct {
	cap, color string
	button     uint16
	x, y       int
}{
	{"Y", "#FFB900", padY, 120, 243}, {"X", "#1E88E5", padX, 60, 269},
	{"B", "#E53935", padB, 180, 269}, {"A", "#43A047", padA, 120, 295},
}

// The places on the screen, in px.
const (
	capSize   = 48
	levelSize = 72
	// The field of the thumb stick, and its middle.
	thumbSize      = 142
	thumbX, thumbY = view.BookWidth / 2, levelSize + 2 + thumbSize/2
	// thumbReach is from the middle to the end of the stick: the knob has a
	// third of the field, and it stays under the finger. thumbDead is the
	// part of it round the middle that does nothing.
	thumbReach, thumbDead = thumbSize/3 - 2, 0.1
	// capReach is how far from the middle of a button a finger presses it.
	capReach = 44
)

type onPad byte

const (
	onNothing onPad = iota
	onStick
	onButtons
)

type gamepad struct {
	pad Pad
	teller
	keys          []uint16 // the keys of the bits in module.Tilt
	centred       bool
	lean, forward float64 // degrees, at the last tilt
	centre        [2]float64
	menu          bool // the key for the centre is down
	// on is what the finger came down on. It stays there until it lifts: a
	// thumb on the stick can go past the edge, and a thumb on the buttons can
	// go from one to the next.
	on     onPad
	sticks module.Sticks
}

// OpenGamepad opens the gamepad app for a gamepad. Its end closes the
// gamepad.
func OpenGamepad(p Pad, log func(string), show func(view.Book)) module.Session {
	s := &gamepad{pad: p, teller: teller{log: log}}
	for _, a := range padArrows {
		s.keys = append(s.keys, a.code)
	}
	for _, k := range padKeys {
		s.keys = append(s.keys, k.code)
	}
	s.keys = append(s.keys, padCentre)
	// Power has no function: its short press can switch the room off, and in
	// a game a thumb is near it. Exit and then Power still work.
	book := view.Book{Pages: []view.Page{{Name: 1, Gamepad: true}}, Keys: []view.HardKey{{Code: core.KeyBack, Short: true}, {Code: core.KeyPower}}}
	for _, code := range s.keys {
		book.Keys = append(book.Keys, view.HardKey{Code: code, Held: true})
	}
	items := []view.Item{
		{X: 8, Y: 0, W: levelSize, H: levelSize, Stick: view.TiltStick},
		{X: 8 + levelSize, W: view.BookWidth - levelSize - 8, H: levelSize, Hints: []view.Hint{{Key: "Menu", Does: "centre"}, {Key: "Exit", Does: "close"}}},
		{X: thumbX - thumbSize/2, Y: thumbY - thumbSize/2, W: thumbSize, H: thumbSize, Stick: view.ThumbStick},
	}
	for i, c := range padCaps {
		items = append(items, view.Item{ID: byte(i + 1), X: c.x - capSize/2, Y: c.y - capSize/2, W: capSize, H: capSize, Cap: c.cap, Color: c.color})
	}
	book.Pages[0].Items = items
	show(book)
	return s
}

func (s *gamepad) Input(in any) bool {
	switch in := in.(type) {
	case module.Key:
		return in.Code != core.KeyBack
	case module.Tilt:
		out := s.state(in)
		s.sticks.X, s.sticks.Y = float64(out.X)/padReach, float64(out.Y)/padReach
		s.told(s.pad.Set(out))
	}
	return true
}

// Sticks gives what the page shows.
func (s *gamepad) Sticks() module.Sticks { return s.sticks }

// finger gives the right stick and the button under the finger: the index
// in padCaps, or -1.
func (s *gamepad) finger(in module.Tilt) (x, y float64, button int) {
	if !in.Finger {
		s.on = onNothing
		return 0, 0, -1
	}
	button = -1
	least := math.Inf(1)
	for i, c := range padCaps {
		if d := math.Hypot(float64(in.X-c.x), float64(in.Y-c.y)); d < least {
			button, least = i, d
		}
	}
	x, y = float64(in.X-thumbX), float64(in.Y-thumbY)
	far := math.Hypot(x, y)
	if s.on == onNothing {
		switch {
		case far <= thumbSize/2:
			s.on = onStick
		case least <= capReach:
			s.on = onButtons
		}
	}
	switch s.on {
	case onStick:
		part := min(max(far/thumbReach-thumbDead, 0)/(1-thumbDead), 1)
		if part == 0 {
			return 0, 0, -1
		}
		return x / far * part, y / far * part, -1
	case onButtons:
		return 0, 0, button
	}
	return 0, 0, -1
}

func (s *gamepad) state(in module.Tilt) PadState {
	var out PadState
	down := map[uint16]bool{}
	for i, code := range s.keys {
		down[code] = in.Keys>>i&1 != 0
	}
	for _, a := range padArrows {
		if down[a.code] {
			out.HatX, out.HatY = out.HatX+a.x, out.HatY+a.y
		}
	}
	buttons := map[uint16]bool{}
	for _, k := range padKeys {
		buttons[k.button] = down[k.code]
	}
	x, y, cap := s.finger(in)
	s.sticks = module.Sticks{ThumbX: x, ThumbY: y, Lit: byte(cap + 1)}
	out.RX, out.RY = int(math.Round(x*padReach)), int(math.Round(y*padReach))
	if cap >= 0 {
		buttons[padCaps[cap].button] = true
	}
	for i, b := range padButtons {
		if buttons[b] {
			out.Buttons |= 1 << i
		}
	}
	again := down[padCentre] && !s.menu
	s.menu = down[padCentre]
	right, up, front := float64(in.Right), float64(in.Up), float64(in.Out)
	if right == 0 && up == 0 && front == 0 {
		return out // not known: the stick is in the centre
	}
	// Both angles are turns round an axis of the surface, so they mean the
	// same at each angle of the centre: flat, upright or between them.
	pull := math.Hypot(up, front)
	s.lean = degrees(math.Atan2(-right, pull))
	if pull >= leastPull {
		s.forward = degrees(math.Atan2(front, up))
	}
	if again || !s.centred {
		s.centred, s.centre = true, [2]float64{s.lean, s.forward}
	}
	out.X = leanSign * stick(s.lean-s.centre[0])
	out.Y = forwardSign * stick(s.forward-s.centre[1])
	return out
}

func degrees(rad float64) float64 { return rad * 180 / math.Pi }

// stick gives the place of the stick for a tilt in degrees.
func stick(tilt float64) int {
	tilt = math.Remainder(tilt, 360)
	part := min(max(math.Abs(tilt)-deadZone, 0)/(fullTilt-deadZone), 1)
	return int(math.Copysign(math.Round(math.Pow(part, curve)*padReach), tilt))
}

// Close releases all, and then removes the gamepad.
func (s *gamepad) Close() {
	s.told(s.pad.Set(PadState{}))
	s.told(s.pad.Close())
}
