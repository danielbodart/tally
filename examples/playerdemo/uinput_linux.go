package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"syscall"
	"unsafe"
)

// The parts of <linux/uinput.h> and <linux/input-event-codes.h>.
const (
	uiSetEvBit, uiSetKeyBit, uiSetRelBit  = 0x40045564, 0x40045565, 0x40045566
	uiDevSetup, uiDevCreate, uiDevDestroy = 0x405c5503, 0x5501, 0x5502

	evSyn, evKey, evRel                 = 0, 1, 2
	relX, relY, relWheel, relWheelHiRes = 0, 1, 8, 11
	btnLeft, btnRight                   = 0x110, 0x111
)

// uinput is a virtual mouse and keyboard. It goes away when it closes.
type uinput struct{ fd int }

func openComputer() (computer, error) {
	fd, err := syscall.Open("/dev/uinput", syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("/dev/uinput: %w", err)
	}
	u := &uinput{fd}
	if err := u.setup(); err != nil {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("/dev/uinput: %w", err)
	}
	return u, nil
}

func (u *uinput) setup() error {
	keys := []uintptr{btnLeft, btnRight, codeShift}
	for _, b := range buttons {
		keys = append(keys, uintptr(b.code))
	}
	for _, c := range typed {
		keys = append(keys, uintptr(c))
	}
	for _, s := range []struct {
		request uintptr
		values  []uintptr
	}{
		{uiSetEvBit, []uintptr{evKey, evRel}},
		{uiSetKeyBit, keys},
		{uiSetRelBit, []uintptr{relX, relY, relWheel, relWheelHiRes}},
	} {
		for _, v := range s.values {
			if err := u.ioctl(s.request, v); err != nil {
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
	copy(setup[8:87], "Harmony remote")
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(u.fd), uiDevSetup, uintptr(unsafe.Pointer(&setup))); e != 0 {
		return e
	}
	return u.ioctl(uiDevCreate, 0)
}

func (u *uinput) ioctl(request, value uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(u.fd), request, value); e != 0 {
		return e
	}
	return nil
}

type inputEvent struct {
	time  syscall.Timeval // the kernel fills it in
	kind  uint16
	code  uint16
	value int32
}

// emit sends events, and the event that ends them.
func (u *uinput) emit(events ...inputEvent) {
	events = append(events, inputEvent{kind: evSyn})
	size := int(unsafe.Sizeof(inputEvent{}))
	b := unsafe.Slice((*byte)(unsafe.Pointer(&events[0])), size*len(events))
	if _, err := syscall.Write(u.fd, b); err != nil {
		log.Printf("/dev/uinput: %v", err)
	}
}

func (u *uinput) Move(x, y, wheel int) {
	var out []inputEvent
	for _, r := range []struct {
		code  uint16
		value int
	}{{relX, x}, {relY, y}, {relWheel, wheel}, {relWheelHiRes, wheel * 120}} {
		if r.value != 0 {
			out = append(out, inputEvent{kind: evRel, code: r.code, value: int32(r.value)})
		}
	}
	u.emit(out...)
}

func (u *uinput) key(code uint16, down bool) {
	e := inputEvent{kind: evKey, code: code}
	if down {
		e.value = 1
	}
	u.emit(e)
}

func (u *uinput) Button(button int, down bool) { u.key(btnLeft+uint16(button), down) }

func (u *uinput) Type(code uint16, shift bool) {
	if shift {
		u.key(codeShift, true)
		defer u.key(codeShift, false)
	}
	u.key(code, true)
	u.key(code, false)
}

func (u *uinput) Close() {
	_ = u.ioctl(uiDevDestroy, 0)
	_ = syscall.Close(u.fd)
}
