//go:build !linux

package lirc

import "errors"

// Device is an open LIRC device. Only Linux has LIRC devices.
type Device struct{}

// Open gives errors.ErrUnsupported: only Linux has LIRC devices.
func Open(string) (*Device, error) { return nil, errors.ErrUnsupported }

func (*Device) Path() string                    { return "" }
func (*Device) Features() Features              { return 0 }
func (*Device) SetSendCarrier(uint32) error     { return errors.ErrUnsupported }
func (*Device) SetSendDutyCycle(uint32) error   { return errors.ErrUnsupported }
func (*Device) SetTransmitterMask(uint32) error { return errors.ErrUnsupported }
func (*Device) Transmitters() (int, error)      { return 0, errors.ErrUnsupported }
func (*Device) Send([]uint32) error             { return errors.ErrUnsupported }
func (*Device) Receive() error                  { return errors.ErrUnsupported }
func (*Device) Read([]Sample) (int, error)      { return 0, errors.ErrUnsupported }
func (*Device) Close() error                    { return nil }
