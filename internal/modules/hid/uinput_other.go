//go:build !linux

package hid

import (
	"errors"
	"fmt"
)

// Uinput gives no target: only Linux has /dev/uinput.
func Uinput() Options {
	none := func() error {
		return fmt.Errorf("the mouse, the keyboard and the gamepad work only on Linux: %w", errors.ErrUnsupported)
	}
	return Options{Open: func(func(string)) (Target, error) {
		return nil, none()
	}, Gamepad: func(func(string)) (Pad, error) {
		return nil, none()
	}}
}
