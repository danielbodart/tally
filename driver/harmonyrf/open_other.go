//go:build !linux

package harmonyrf

import "errors"

// List gives nothing: only Linux has hidraw nodes.
func List() []Node { return nil }

// Open fails: only Linux has hidraw nodes.
func Open(string) (Port, error) { return nil, errors.ErrUnsupported }

// Firmware fails, as Open.
func Firmware(string) (string, error) { return "", errors.ErrUnsupported }
