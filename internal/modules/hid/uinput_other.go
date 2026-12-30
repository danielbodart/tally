//go:build !linux

package hid

import (
	"errors"
	"fmt"
)

// Uinput gives no target: only Linux has /dev/uinput.
func Uinput() Options {
	return Options{Open: func(func(string)) (Target, error) {
		return nil, fmt.Errorf("the mouse and the keyboard work only on Linux: %w", errors.ErrUnsupported)
	}}
}
