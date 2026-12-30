//go:build amd64 || arm64 || arm || 386 || riscv64

package uinput

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

const path = "/dev/uinput"

// The parts of linux/uinput.h and linux/input-event-codes.h. The numbers
// of the ioctls are those of the systems in the build line.
const (
	uiSetEvBit, uiSetKeyBit, uiSetRelBit  = 0x40045564, 0x40045565, 0x40045566
	uiDevSetup, uiDevCreate, uiDevDestroy = 0x405c5503, 0x5501, 0x5502

	evSyn, evKey, evRel                 = 0, 1, 2
	relX, relY, relWheel, relWheelHiRes = 0, 1, 8, 11
)

// device is an open virtual device. It goes away when it closes. One
// goroutine at a time can use it.
type device struct{ fd int }

// Mouse is an open virtual mouse, with two buttons and a wheel.
type Mouse struct{ device }

// OpenMouse makes a mouse with a name (at most 79 bytes).
func OpenMouse(name string) (*Mouse, error) {
	d, err := open(name, []uint16{ButtonLeft, ButtonRight}, []uint16{relX, relY, relWheel, relWheelHiRes})
	if err != nil {
		return nil, err
	}
	return &Mouse{d}, nil
}

// Keyboard is an open virtual keyboard.
type Keyboard struct{ device }

// OpenKeyboard makes a keyboard with a name (at most 79 bytes). It can
// press only the keys of keys, by their Linux codes.
func OpenKeyboard(name string, keys []uint16) (*Keyboard, error) {
	d, err := open(name, keys, nil)
	if err != nil {
		return nil, err
	}
	return &Keyboard{d}, nil
}

func open(name string, keys, axes []uint16) (device, error) {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return device{}, fmt.Errorf("%s: %w", path, err)
	}
	d := device{fd}
	if err := d.setup(name, keys, axes); err != nil {
		_ = syscall.Close(fd)
		return device{}, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

func (d device) setup(name string, keys, axes []uint16) error {
	types := []uint16{evKey}
	if len(axes) > 0 {
		types = append(types, evRel)
	}
	for _, s := range []struct {
		request uintptr
		values  []uint16
	}{
		{uiSetEvBit, types},
		{uiSetKeyBit, keys},
		{uiSetRelBit, axes},
	} {
		for _, v := range s.values {
			if err := d.ioctl(s.request, uintptr(v)); err != nil {
				return err
			}
		}
	}
	// struct uinput_setup: the bus (USB), vendor, product, version, a name
	// of 80 bytes, and the count of the force effects.
	var setup [92]byte
	for i, v := range []uint16{3, 0x1209, 0x7a11, 1} {
		binary.NativeEndian.PutUint16(setup[2*i:], v)
	}
	copy(setup[8:87], name)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), uiDevSetup, uintptr(unsafe.Pointer(&setup))); e != 0 {
		return e
	}
	return d.ioctl(uiDevCreate, 0)
}

func (d device) ioctl(request, value uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), request, value); e != 0 {
		return e
	}
	return nil
}

type event struct {
	time  syscall.Timeval // the kernel fills it in
	kind  uint16
	code  uint16
	value int32
}

// emit sends events, and the event that ends them.
func (d device) emit(events ...event) error {
	events = append(events, event{kind: evSyn})
	size := int(unsafe.Sizeof(event{}))
	b := unsafe.Slice((*byte)(unsafe.Pointer(&events[0])), size*len(events))
	if _, err := syscall.Write(d.fd, b); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Move moves the pointer, and turns the wheel by steps: up is above 0.
func (d *Mouse) Move(x, y, wheel int) error {
	var out []event
	for _, r := range []struct {
		code  uint16
		value int
	}{{relX, x}, {relY, y}, {relWheel, wheel}, {relWheelHiRes, wheel * 120}} {
		if r.value != 0 {
			out = append(out, event{kind: evRel, code: r.code, value: int32(r.value)})
		}
	}
	return d.emit(out...)
}

// Button presses or releases ButtonLeft or ButtonRight.
func (d *Mouse) Button(code uint16, down bool) error { return d.key(code, down) }

// Key presses or releases a key.
func (d *Keyboard) Key(code uint16, down bool) error { return d.key(code, down) }

func (d device) key(code uint16, down bool) error {
	e := event{kind: evKey, code: code}
	if down {
		e.value = 1
	}
	return d.emit(e)
}

// Close removes the device. The kernel releases its keys.
func (d device) Close() error {
	_ = d.ioctl(uiDevDestroy, 0)
	return syscall.Close(d.fd)
}
