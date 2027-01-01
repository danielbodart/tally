//go:build !(linux && (amd64 || arm64 || arm || 386 || riscv64))

package uinput

import "errors"

// Mouse is an open virtual mouse. Only Linux has one.
type Mouse struct{}

// OpenMouse gives errors.ErrUnsupported.
func OpenMouse(string) (*Mouse, error) { return nil, errors.ErrUnsupported }

func (*Mouse) Move(int, int, int, int) error { return errors.ErrUnsupported }
func (*Mouse) Button(uint16, bool) error     { return errors.ErrUnsupported }
func (*Mouse) Close() error                  { return nil }

// Keyboard is an open virtual keyboard. Only Linux has one.
type Keyboard struct{}

// OpenKeyboard gives errors.ErrUnsupported.
func OpenKeyboard(string, []uint16) (*Keyboard, error) { return nil, errors.ErrUnsupported }

func (*Keyboard) Key(uint16, bool) error { return errors.ErrUnsupported }
func (*Keyboard) Close() error           { return nil }

// Gamepad is an open virtual gamepad. Only Linux has one.
type Gamepad struct{}

// OpenGamepad gives errors.ErrUnsupported.
func OpenGamepad(string, []uint16, int) (*Gamepad, error) { return nil, errors.ErrUnsupported }

func (*Gamepad) Set(PadState) error { return errors.ErrUnsupported }
func (*Gamepad) Close() error       { return nil }
