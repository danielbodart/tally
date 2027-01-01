package hid

import (
	"math"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// PadState is all of a gamepad. The zero value has no button down and the
// stick in the centre.
type PadState struct {
	Buttons    uint16 // the ones that are down: a bit is the index in padButtons
	X, Y       int    // the stick, from -padReach to padReach: right and down are above 0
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

// padZones are the four parts of the screen:
// upper left, upper right, lower left, lower right. The letters are those
// of an Xbox gamepad.
var padZones = []struct {
	cap    string
	button uint16
}{{"X", padX}, {"Y", padY}, {"A", padA}, {"B", padB}}

type gamepad struct {
	pad Pad
	teller
	keys          []uint16 // the keys of the bits in module.Tilt
	centred       bool
	lean, forward float64 // degrees, at the last tilt
	centre        [2]float64
	menu          bool // the key for the centre is down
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
	const w, h = view.BookWidth / 2, view.BookHeight / 2
	for i, z := range padZones {
		book.Pages[0].Items = append(book.Pages[0].Items,
			view.Item{ID: byte(i + 1), X: i % 2 * w, Y: i / 2 * h, W: w, H: h, Cap: z.cap})
	}
	show(book)
	return s
}

func (s *gamepad) Input(in any) bool {
	switch in := in.(type) {
	case module.Key:
		return in.Code != core.KeyBack
	case module.Tilt:
		s.told(s.pad.Set(s.state(in)))
	}
	return true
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
	if i := int(in.Touch) - 1; i >= 0 && i < len(padZones) {
		buttons[padZones[i].button] = true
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
