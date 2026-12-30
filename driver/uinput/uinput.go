// Package uinput makes a virtual mouse or a virtual keyboard on Linux, with
// /dev/uinput: syscall ioctls only, no cgo and no third-party module. It
// has no package state.
//
// The mouse and the keyboard are two devices, never one. A program that
// remaps keys, such as keyd, takes each device with keys for itself, and
// types them again from a device of its own. It does not pass movements
// on, so the pointer of a device that is both does not move.
//
// The user needs write access to /dev/uinput. On other systems Open gives
// errors.ErrUnsupported.
package uinput

// The key codes of the mouse buttons, from linux/input-event-codes.h.
const (
	ButtonLeft  uint16 = 0x110
	ButtonRight uint16 = 0x111
)
