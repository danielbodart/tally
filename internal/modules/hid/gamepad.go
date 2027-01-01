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

// The right stick of the gamepad, from how a person holds the surface.
const (
	fullTilt = 35.0 // degrees from the centre to the end of the stick
	deadZone = 3.0  // degrees round the centre that do nothing
	// curve makes small tilts smaller, so that a person can aim: the part of
	// the way to the end has this power. 1 is a straight line.
	curve = 1.4
	// Change a sign here if a direction is the wrong way round.
	leanSign    = -1 // the right hand goes down: the stick goes to the left
	forwardSign = +1 // the upper edge goes away from the person: the stick goes down
	// leastPull is the part of the gravity, in 1/1000, that forward and back
	// need. With less, the surface is on its side, and the last value stays.
	leastPull = 300
)

// A person holds the surface sideways in two hands, with its top to the left.
// The screen is then under the left thumb, and the arrows and the colour keys
// are under the right one, as on an Xbox gamepad. So the Up key points left,
// and so on.
var padArrows = []struct {
	code uint16
	x, y int
}{{core.KeyUp, -1, 0}, {core.KeyDown, 1, 0}, {core.KeyLeft, 0, 1}, {core.KeyRight, 0, -1}}

// padCaps are the colour keys of a remote, with the letters that have these
// colours on an Xbox gamepad. They are in the order of the keys, from the
// upper edge. The screen shows them in the same order, and they also work
// there.
var padCaps = [...]struct {
	code, button uint16
	cap, color   string
}{
	{core.KeyBlue, padX, "X", "#1FA2E8"}, {core.KeyYellow, padY, "Y", "#F2D21B"},
	{core.KeyGreen, padA, "A", "#52B83A"}, {core.KeyRed, padB, "B", "#E8413C"},
}

// padKeys are the other keys. Forward and Stop are at the left end of the
// upper edge. Guide and DVR are next to the colour keys.
var padKeys = []struct{ code, button uint16 }{
	{core.KeyOK, padA},
	{core.KeyMenu, padStart}, {core.KeyInfo, padSelect}, {core.KeyHome, padMode},
	{core.KeyForward, padLeftTrigger}, {core.KeyStop, padLeft},
	{core.KeyGuide, padRightTrigger}, {core.KeyDVR, padRight},
}

// The places on the screen, in px. As the person sees it, the stick is a
// square at the top left. The tilt has a bar under it and one at its right.
// The letters go down the right side, next to their keys, and between them
// and the bars is the help.
const (
	barWide   = 20
	stickSize = view.BookWidth - barWide - 4
	capWide   = 38
	capHigh   = view.BookWidth / 4
	capsAt    = view.BookHeight - capWide
	hintsAt   = view.BookWidth + 2
	hintHigh  = 37
	centreAt  = 3 * capHigh // from here down, a tap on the help sets the centre
	// stickReach is the circle where the stick is at its end, from the middle.
	// A finger can go past it, up to the edge of the square. stickDead is the
	// part of it round the middle that does nothing.
	stickReach, stickDead = 80, 0.1
	// nearEdge is how far from the edge of the square a finger feels it.
	nearEdge = 8
	barReach = (stickSize-barWide)/2 - 1
)

// turned gives an item for a place as the person sees it.
func turned(x, y, w, h int) view.Item {
	return view.Item{X: view.BookWidth - y - h, Y: x, W: h, H: w}
}

type onPad byte

const (
	onNothing onPad = iota
	onStick
	onCap
	onOther
)

type gamepad struct {
	pad Pad
	teller
	keys          []uint16 // the keys of the bits in module.Tilt
	centred       bool
	lean, forward float64 // degrees, at the last tilt
	centre        [2]float64
	zone          byte // where the thumb is: 0 in the circle, 1 past it, 2 at the edge
	buzz          int  // pulses that the surface did not take yet
	// on is what each finger came down on. It stays there until it lifts.
	on     [2]onPad
	cap    [2]int // the letter under each finger, for onCap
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
	for _, c := range padCaps {
		s.keys = append(s.keys, c.code)
	}
	// Power has no function: its short press can switch the room off, and in
	// a game a thumb is near it. Exit and then Power still work.
	book := view.Book{Pages: []view.Page{{Name: 1, Gamepad: true}}, Keys: []view.HardKey{{Code: core.KeyBack, Short: true}, {Code: core.KeyPower}}}
	for _, code := range s.keys {
		book.Keys = append(book.Keys, view.HardKey{Code: code, Held: true})
	}
	thumb, lean, forward := turned(0, 0, stickSize, stickSize), turned(0, view.BookWidth-barWide, stickSize, barWide), turned(view.BookWidth-barWide, 0, barWide, stickSize)
	thumb.Stick, thumb.Reach = view.ThumbStick, stickReach
	// The person sees the screen turned: across is up and down on it.
	lean.Stick, lean.Reach = view.TiltY, barReach
	forward.Stick, forward.Reach = view.TiltX, barReach
	closes, centre := turned(hintsAt, 0, capsAt-hintsAt, hintHigh), turned(hintsAt, view.BookWidth-hintHigh, capsAt-hintsAt, hintHigh)
	closes.Hints, centre.Hints = []view.Hint{{Key: "Exit", Does: "close"}}, []view.Hint{{Key: "Tap", Does: "centre"}}
	items := []view.Item{thumb, lean, forward, closes, centre}
	for i, c := range padCaps {
		item := turned(capsAt, i*capHigh, capWide, capHigh)
		item.ID, item.Cap, item.Color = byte(i+1), c.cap, c.color
		items = append(items, item)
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
		s.told(s.pad.Set(s.state(in)))
	}
	return true
}

// Sticks gives what the page shows.
func (s *gamepad) Sticks() module.Sticks { return s.sticks }

// Buzz gives the pulses for the thumb: one at the circle, and two at the edge
// of the square.
func (s *gamepad) Buzz() int {
	n := s.buzz
	s.buzz = 0
	return n
}

// touch finds what the fingers are on. It gives the left stick, the letters,
// and if a finger came down on the help for the centre.
func (s *gamepad) touch(in module.Tilt) (x, y float64, caps [len(padCaps)]bool, centre bool) {
	stick := false
	for i, f := range in.Fingers {
		if !f.Down {
			s.on[i] = onNothing
			continue
		}
		if s.on[i] == onNothing {
			s.on[i] = onOther
			switch across, down := f.Y, view.BookWidth-1-f.X; {
			case across < stickSize && down < stickSize:
				if s.on[1-i] != onStick {
					s.on[i] = onStick
					s.zone = 0
				}
			case across >= capsAt:
				s.on[i], s.cap[i] = onCap, min(max(down/capHigh, 0), len(padCaps)-1)
			case across >= view.BookWidth && down >= centreAt:
				centre = true
			}
		}
		switch s.on[i] {
		case onStick:
			stick = true
			x, y = s.thumb(f)
		case onCap:
			caps[s.cap[i]] = true
		}
	}
	if !stick {
		s.zone = 0
	}
	return x, y, caps, centre
}

// thumb gives the stick for a finger. Right for the person is down on the
// screen, and up is right. Outside the square the stick is in the centre,
// until the finger comes back.
func (s *gamepad) thumb(f module.Finger) (x, y float64) {
	x, y = float64(f.Y-stickSize/2), float64(view.BookWidth-stickSize/2-f.X)
	far, side := math.Hypot(x, y), max(math.Abs(x), math.Abs(y))
	// Each limit is a little nearer for the way back, so that a finger that
	// rests on it gives no more pulses.
	in := func(zone byte, limit, at float64) bool {
		if s.zone >= zone {
			limit -= 6
		}
		return at >= limit
	}
	zone := byte(0)
	if in(2, stickSize/2-nearEdge, side) {
		zone = 2
	} else if in(1, stickReach, far) {
		zone = 1
	}
	if zone > s.zone {
		s.buzz = int(zone)
	}
	s.zone = zone
	if side > stickSize/2 {
		return 0, 0
	}
	part := min(max(far/stickReach-stickDead, 0)/(1-stickDead), 1)
	if part == 0 {
		return 0, 0
	}
	return x / far * part, y / far * part
}

// onScreen gives a stick as the screen has it, and not as the person.
func onScreen(x, y float64) (float64, float64) { return -y, x }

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
	x, y, caps, again := s.touch(in)
	s.sticks = module.Sticks{}
	for i, c := range padCaps {
		buttons[c.button] = buttons[c.button] || down[c.code] || caps[i]
		if buttons[c.button] {
			s.sticks.Lit = byte(i + 1)
		}
	}
	s.sticks.ThumbX, s.sticks.ThumbY = onScreen(x, y)
	out.X, out.Y = int(math.Round(x*padReach)), int(math.Round(y*padReach))
	for i, b := range padButtons {
		if buttons[b] {
			out.Buttons |= 1 << i
		}
	}
	// As the person has it: the top of the surface is the left side, and its
	// right side is the upper edge.
	right, up, front := float64(-in.Up), float64(in.Right), float64(in.Out)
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
	out.RX = leanSign * stick(s.lean-s.centre[0])
	out.RY = forwardSign * stick(s.forward-s.centre[1])
	s.sticks.X, s.sticks.Y = onScreen(float64(out.RX)/padReach, float64(out.RY)/padReach)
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
