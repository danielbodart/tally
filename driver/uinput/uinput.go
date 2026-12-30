// Package uinput makes a virtual mouse and keyboard on Linux, with
// /dev/uinput: syscall ioctls only, no cgo and no third-party module. It
// has no package state.
//
// The user needs write access to /dev/uinput. On other systems Open gives
// errors.ErrUnsupported.
package uinput

// The key codes of the mouse buttons, from linux/input-event-codes.h.
const (
	ButtonLeft  uint16 = 0x110
	ButtonRight uint16 = 0x111
)
