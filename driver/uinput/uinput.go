// Package uinput makes a virtual mouse, keyboard or gamepad on Linux, with
// /dev/uinput: syscall ioctls only, no cgo and no third-party module. It
// has no package state.
//
// The mouse and the keyboard are two devices, never one. A program that
// remaps keys, such as keyd, takes each device with keys for itself, and
// types them again from a device of its own. It does not pass movements
// on, so the pointer of a device that is both does not move. The gamepad is
// a third device: a system decides for a whole device what it is.
//
// The user needs write access to /dev/uinput. On other systems Open gives
// errors.ErrUnsupported.
package uinput

// The key codes of the mouse buttons, from linux/input-event-codes.h.
const (
	ButtonLeft  uint16 = 0x110
	ButtonRight uint16 = 0x111
)

// PadState is all of a gamepad. The zero value has no button down and the
// stick in the centre.
type PadState struct {
	Buttons    uint16 // the ones that are down: bit 0 is the first one of OpenGamepad
	X, Y       int    // the left stick: right and down are above 0
	RX, RY     int    // the right stick
	HatX, HatY int    // the arrows: -1, 0 or 1, and right and down are above 0
}
