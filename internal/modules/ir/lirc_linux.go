package ir

// The adapter of the module: a Device over driver/lirc. It is the only
// file of the module that imports the LIRC driver.

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/danielbodart/tally/driver/lirc"
)

// LIRC gives the driver of the LIRC devices of Linux, /dev/lirc*. On
// other systems it gives no driver.
func LIRC() Options { return Options{Open: openLIRC} }

func openLIRC(path string) (Device, error) {
	d, err := lirc.Open(path)
	if err != nil {
		return nil, err
	}
	return linuxDevice{d}, nil
}

type linuxDevice struct{ d *lirc.Device }

func (l linuxDevice) Can() Can {
	f := l.d.Features()
	return Can{
		Send:    f.Has(lirc.CanSendPulse),
		Carrier: f.Has(lirc.CanSetSendCarrier),
		Duty:    f.Has(lirc.CanSetSendDutyCycle),
		Ports:   f.Has(lirc.CanSetTransmitterMask),
		Receive: f.Has(lirc.CanRecMode2),
	}
}

func (l linuxDevice) SetCarrier(hz int) error    { return gone(l.d.SetSendCarrier(uint32(hz))) }
func (l linuxDevice) SetDuty(percent int) error  { return gone(l.d.SetSendDutyCycle(uint32(percent))) }
func (l linuxDevice) SetPorts(mask uint32) error { return gone(l.d.SetTransmitterMask(mask)) }
func (l linuxDevice) Transmitters() (int, error) {
	n, err := l.d.Transmitters()
	return n, gone(err)
}
func (l linuxDevice) Send(pulses []uint32) error { return gone(l.d.Send(pulses)) }
func (l linuxDevice) Close() error               { return l.d.Close() }

func (l linuxDevice) Receive(each func(d int, timeout bool)) error {
	if err := l.d.Receive(); err != nil {
		return gone(err)
	}
	buf := make([]lirc.Sample, 256)
	for {
		n, err := l.d.Read(buf)
		for _, s := range buf[:n] {
			switch s.Kind() {
			case lirc.Pulse, lirc.Space:
				each(s.Signed(), false)
			case lirc.Timeout:
				each(s.Signed(), true)
			}
		}
		if err != nil {
			if errors.Is(err, os.ErrClosed) {
				return nil
			}
			return gone(err)
		}
	}
}

// gone marks the errors of a device that went away: an unplug gives
// ENODEV, or EIO from the USB driver.
func gone(err error) error {
	if errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.EIO) {
		return fmt.Errorf("%w: %w", err, ErrGone)
	}
	return err
}
