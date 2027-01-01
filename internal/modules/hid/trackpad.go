package hid

import (
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// maxClicks is the most clicks of one Pointer. More of them come only
// after a long silence, and are too late.
const maxClicks = 3

type trackpad struct {
	target  Target
	buttons byte // the mouse buttons that are down, as in module.Pointer
}

// OpenTrackpad opens the trackpad for a target. Its end does not close the
// target.
func OpenTrackpad(t Target, show func(view.Book)) module.Session {
	// OK and Menu are the mouse buttons, and Up and Down the wheel. They come
	// in the Pointer, so here they have no function.
	show(view.Book{Pages: []view.Page{{Name: 1, Title: "Trackpad", Pad: true}},
		Keys: []view.HardKey{{Code: core.KeyBack, Short: true}, {Code: core.KeyOK}, {Code: core.KeyMenu}, {Code: core.KeyUp}, {Code: core.KeyDown}}})
	return &trackpad{target: t}
}

func (s *trackpad) Input(in any) bool {
	switch in := in.(type) {
	case module.Key:
		return in.Code != core.KeyBack
	case module.Pointer:
		if in.X != 0 || in.Y != 0 || in.Wheel != 0 || in.Pan != 0 {
			s.target.Move(in.X, in.Y, in.Wheel, in.Pan)
		}
		s.press(in.Buttons)
		for button, clicks := range [2]int{in.Taps, in.Holds} {
			for range min(clicks, maxClicks) {
				s.target.Button(button, true)
				s.target.Button(button, false)
			}
		}
	}
	return true
}

// press gives the mouse buttons that are down now.
func (s *trackpad) press(buttons byte) {
	for b := range 2 {
		if bit := byte(1) << b; (buttons^s.buttons)&bit != 0 {
			s.target.Button(b, buttons&bit != 0)
		}
	}
	s.buttons = buttons
}

// Close releases the buttons.
func (s *trackpad) Close() { s.press(0) }
