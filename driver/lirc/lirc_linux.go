package lirc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

// The ioctls of linux/lirc.h: _IOR and _IOW of 'i' with a __u32.
const (
	ior = iocRead<<iocDirShift | 4<<iocSizeShift | 'i'<<8
	iow = iocWrite<<iocDirShift | 4<<iocSizeShift | 'i'<<8

	getFeatures         = ior | 0x00
	setRecMode          = iow | 0x12
	setSendCarrier      = iow | 0x13
	setSendDutyCycle    = iow | 0x15
	setTransmitterMask  = iow | 0x17
	setRecTimeoutReport = iow | 0x19
)

// modeMode2 is LIRC_MODE_MODE2: the receive mode of pulses and spaces.
const modeMode2 = 0x00000004

// Device is an open LIRC device. Its methods are safe from more than one
// goroutine, but a send and its carrier and mask belong together: one
// caller at a time should send.
type Device struct {
	f        *os.File
	rc       syscall.RawConn
	path     string
	features Features
}

// Open opens a LIRC device, such as "/dev/lirc0", for send and receive,
// and reads its features.
func Open(path string) (*Device, error) {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	rc, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil, err
	}
	d := &Device{f: f, rc: rc, path: path}
	v, err := d.ioctl(getFeatures, 0)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("lirc: %s: LIRC_GET_FEATURES: %w (not a LIRC device?)", path, err)
	}
	d.features = Features(v)
	return d, nil
}

// ioctl calls an ioctl with a pointer to a __u32 that holds v. It gives
// the __u32 after the call. A positive return value of the call is an
// error of the type tooMany.
func (d *Device) ioctl(req uintptr, v uint32) (uint32, error) {
	var r1 uintptr
	var errno syscall.Errno
	err := d.rc.Control(func(fd uintptr) {
		r1, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&v)))
	})
	if err != nil {
		return 0, err
	}
	if errno != 0 {
		return 0, errno
	}
	if r1 > 0 {
		return 0, tooMany(r1)
	}
	return v, nil
}

// tooMany is the answer of LIRC_SET_TRANSMITTER_MASK to a mask with a
// bit for a port that the device does not have: its number of ports.
type tooMany uintptr

func (t tooMany) Error() string {
	return "the device has " + strconv.Itoa(int(t)) + " transmitters"
}

// Path gives the path of the device.
func (d *Device) Path() string { return d.path }

// Features gives what the device can do.
func (d *Device) Features() Features { return d.features }

func (d *Device) need(f Features, what string) error {
	if !d.features.Has(f) {
		return fmt.Errorf("lirc: %s cannot %s", d.path, what)
	}
	return nil
}

// SetSendCarrier sets the carrier of the next sends, in Hz.
func (d *Device) SetSendCarrier(hz uint32) error {
	if err := d.need(CanSetSendCarrier, "set the carrier"); err != nil {
		return err
	}
	_, err := d.ioctl(setSendCarrier, hz)
	return d.wrap("LIRC_SET_SEND_CARRIER", err)
}

// SetSendDutyCycle sets the duty cycle of the carrier, in percent.
func (d *Device) SetSendDutyCycle(percent uint32) error {
	if err := d.need(CanSetSendDutyCycle, "set the duty cycle"); err != nil {
		return err
	}
	_, err := d.ioctl(setSendDutyCycle, percent)
	return d.wrap("LIRC_SET_SEND_DUTY_CYCLE", err)
}

// Transmitters gives the number of ports that the device can choose
// with a mask. It asks with a mask of all bits: the device refuses it
// and tells its number, with no change.
func (d *Device) Transmitters() (int, error) {
	if err := d.need(CanSetTransmitterMask, "choose a transmitter"); err != nil {
		return 0, err
	}
	_, err := d.ioctl(setTransmitterMask, ^uint32(0))
	var n tooMany
	if errors.As(err, &n) {
		return int(n), nil
	}
	if err == nil {
		return 32, nil
	}
	return 0, d.wrap("LIRC_SET_TRANSMITTER_MASK", err)
}

// SetTransmitterMask chooses the ports of the next sends: bit 0 is port
// 1. A bit for a port that the device does not have is an error that
// tells the number of ports.
func (d *Device) SetTransmitterMask(mask uint32) error {
	if err := d.need(CanSetTransmitterMask, "choose a transmitter"); err != nil {
		return err
	}
	_, err := d.ioctl(setTransmitterMask, mask)
	return d.wrap("LIRC_SET_TRANSMITTER_MASK", err)
}

// Send sends one pulse train, in µs, from a mark to a mark. It returns
// when the device has sent it.
func (d *Device) Send(pulses []uint32) error {
	if err := d.need(CanSendPulse, "send"); err != nil {
		return err
	}
	if len(pulses)%2 == 0 {
		return errors.New("lirc: a pulse train must end with a mark: an odd number of values")
	}
	b := make([]byte, 4*len(pulses))
	for i, p := range pulses {
		binary.NativeEndian.PutUint32(b[4*i:], p)
	}
	var n int
	var werr error
	// The kernel does not give EAGAIN on a write, so the write never
	// waits for the poller.
	err := d.rc.Write(func(fd uintptr) bool {
		n, werr = syscall.Write(int(fd), b)
		return true
	})
	if err == nil {
		err = werr
	}
	if err == nil && n != len(b) {
		err = fmt.Errorf("wrote %d of %d bytes", n, len(b))
	}
	return d.wrap("write", err)
}

// Receive sets the receive mode to mode2, with timeout reports, so Read
// gives pulses, spaces and timeouts.
func (d *Device) Receive() error {
	if err := d.need(CanRecMode2, "receive mode2"); err != nil {
		return err
	}
	if _, err := d.ioctl(setRecMode, modeMode2); err != nil {
		return d.wrap("LIRC_SET_REC_MODE", err)
	}
	// Old kernels lack the timeout reports; then a press ends at the
	// next press.
	_, _ = d.ioctl(setRecTimeoutReport, 1)
	return nil
}

// Read reads received samples into buf. It blocks until a sample comes
// or Close.
func (d *Device) Read(buf []Sample) (int, error) {
	b := make([]byte, 4*len(buf))
	n, err := d.f.Read(b)
	for i := range n / 4 {
		buf[i] = Sample(binary.NativeEndian.Uint32(b[4*i:]))
	}
	return n / 4, err
}

// Close closes the device. A Read that waits returns.
func (d *Device) Close() error { return d.f.Close() }

func (d *Device) wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("lirc: %s: %s: %w", d.path, what, err)
}
