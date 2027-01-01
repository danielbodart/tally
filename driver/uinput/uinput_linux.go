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
	uiSetAbsBit, uiAbsSetup               = 0x40045567, 0x401c5504
	uiDevSetup, uiDevCreate, uiDevDestroy = 0x405c5503, 0x5501, 0x5502

	evSyn, evKey, evRel, evAbs                               = 0, 1, 2, 3
	relX, relY, relPan, relWheel, relWheelHiRes, relPanHiRes = 0, 1, 6, 8, 11, 12
	absX, absY, absRX, absRY                                 = 0, 1, 3, 4
	absHatX, absHatY                                         = 16, 17
)

// device is an open virtual device. It goes away when it closes. One
// goroutine at a time can use it.
type device struct{ fd int }

// Mouse is an open virtual mouse, with two buttons and two wheels.
type Mouse struct{ device }

// OpenMouse makes a mouse with a name (at most 79 bytes).
func OpenMouse(name string) (*Mouse, error) {
	d, err := open(name, []uint16{ButtonLeft, ButtonRight}, []uint16{relX, relY, relPan, relWheel, relWheelHiRes, relPanHiRes}, nil)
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
	d, err := open(name, keys, nil, nil)
	if err != nil {
		return nil, err
	}
	return &Keyboard{d}, nil
}

// Gamepad is an open virtual gamepad: a stick, a hat and buttons.
type Gamepad struct {
	device
	buttons []uint16
}

// OpenGamepad makes a gamepad with a name (at most 79 bytes) and at most 16
// buttons, by their Linux codes. The stick goes from -reach to reach.
//
// udev calls a device with BTN_SOUTH and the axes X and Y a joystick, and
// gives the person at the computer access to it. SDL finds a gamepad by
// BTN_SOUTH, and needs no entry in its list of gamepads for these codes.
func OpenGamepad(name string, buttons []uint16, reach int) (*Gamepad, error) {
	// No fuzz and no flat part: the values are filtered, and have a dead
	// zone, before they come here.
	d, err := open(name, buttons, nil, []axis{{absX, int32(reach)}, {absY, int32(reach)}, {absRX, int32(reach)}, {absRY, int32(reach)}, {absHatX, 1}, {absHatY, 1}})
	if err != nil {
		return nil, err
	}
	return &Gamepad{d, buttons}, nil
}

// axis is an absolute axis, from -reach to reach.
type axis struct {
	code  uint16
	reach int32
}

func open(name string, keys, rel []uint16, abs []axis) (device, error) {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return device{}, fmt.Errorf("%s: %w", path, err)
	}
	d := device{fd}
	if err := d.setup(name, keys, rel, abs); err != nil {
		_ = syscall.Close(fd)
		return device{}, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

func (d device) setup(name string, keys, rel []uint16, abs []axis) error {
	types := []uint16{evKey}
	if len(rel) > 0 {
		types = append(types, evRel)
	}
	if len(abs) > 0 {
		types = append(types, evAbs)
	}
	for _, s := range []struct {
		request uintptr
		values  []uint16
	}{
		{uiSetEvBit, types},
		{uiSetKeyBit, keys},
		{uiSetRelBit, rel},
	} {
		for _, v := range s.values {
			if err := d.ioctl(s.request, uintptr(v)); err != nil {
				return err
			}
		}
	}
	for _, a := range abs {
		if err := d.ioctl(uiSetAbsBit, uintptr(a.code)); err != nil {
			return err
		}
		// struct uinput_abs_setup: the code, then the value, least, most,
		// fuzz, flat and resolution.
		v := [7]int32{2: -a.reach, 3: a.reach}
		*(*uint16)(unsafe.Pointer(&v)) = a.code
		if err := d.ioctlAt(uiAbsSetup, unsafe.Pointer(&v)); err != nil {
			return err
		}
	}
	// struct uinput_setup: the bus (USB), vendor, product, version, a name
	// of 80 bytes, and the count of the force effects.
	var setup [92]byte
	for i, v := range []uint16{3, 0x1209, 0x7a11, 1} {
		binary.NativeEndian.PutUint16(setup[2*i:], v)
	}
	copy(setup[8:87], name)
	if err := d.ioctlAt(uiDevSetup, unsafe.Pointer(&setup)); err != nil {
		return err
	}
	return d.ioctl(uiDevCreate, 0)
}

func (d device) ioctl(request, value uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), request, value); e != 0 {
		return e
	}
	return nil
}

func (d device) ioctlAt(request uintptr, value unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(d.fd), request, uintptr(value)); e != 0 {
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

// Move moves the pointer, and turns the two wheels by steps: up and right
// are above 0.
func (d *Mouse) Move(x, y, wheel, pan int) error {
	var out []event
	for _, r := range []struct {
		code  uint16
		value int
	}{{relX, x}, {relY, y}, {relWheel, wheel}, {relWheelHiRes, wheel * 120}, {relPan, pan}, {relPanHiRes, pan * 120}} {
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

// Set gives the gamepad a state. The kernel passes on only what changed.
func (d *Gamepad) Set(s PadState) error {
	out := []event{{kind: evAbs, code: absX, value: int32(s.X)}, {kind: evAbs, code: absY, value: int32(s.Y)},
		{kind: evAbs, code: absRX, value: int32(s.RX)}, {kind: evAbs, code: absRY, value: int32(s.RY)},
		{kind: evAbs, code: absHatX, value: int32(s.HatX)}, {kind: evAbs, code: absHatY, value: int32(s.HatY)}}
	for i, code := range d.buttons {
		out = append(out, event{kind: evKey, code: code, value: int32(s.Buttons >> i & 1)})
	}
	return d.emit(out...)
}

// Close removes the device. The kernel releases its keys.
func (d device) Close() error {
	_ = d.ioctl(uiDevDestroy, 0)
	return syscall.Close(d.fd)
}
