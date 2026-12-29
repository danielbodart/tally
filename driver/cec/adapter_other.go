//go:build !linux

package cec

import "context"

// Adapter is a CEC adapter. Only Linux has one: on this system, Open
// fails with ErrUnsupported.
type Adapter struct{}

// Open fails with ErrUnsupported: the kernel CEC API is Linux only.
func Open(string) (*Adapter, error) { return nil, ErrUnsupported }

func (*Adapter) Path() string                            { return "" }
func (*Adapter) Info() (Info, error)                     { return Info{}, ErrUnsupported }
func (*Adapter) Claim(string) (LogAddr, error)           { return 0, ErrUnsupported }
func (*Adapter) Release() error                          { return ErrUnsupported }
func (*Adapter) Follow() error                           { return ErrUnsupported }
func (*Adapter) Self() (LogAddr, bool)                   { return 0, false }
func (*Adapter) Transmit(context.Context, Message) error { return ErrUnsupported }
func (*Adapter) Messages() <-chan Message                { return nil }
func (*Adapter) Events() <-chan Event                    { return nil }
func (*Adapter) Done() <-chan struct{}                   { return nil }
func (*Adapter) Close() error                            { return nil }
