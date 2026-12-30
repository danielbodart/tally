//go:build !(linux && (amd64 || arm64 || arm || 386 || riscv64))

package uinput

import "errors"

// Device is an open virtual mouse and keyboard. Only Linux has them.
type Device struct{}

// Open gives errors.ErrUnsupported.
func Open(string, []uint16) (*Device, error) { return nil, errors.ErrUnsupported }

func (*Device) Move(int, int, int) error { return errors.ErrUnsupported }
func (*Device) Key(uint16, bool) error   { return errors.ErrUnsupported }
func (*Device) Close() error             { return nil }
