//go:build amd64 || arm64 || arm || 386 || riscv64

package uinput

import (
	"slices"
	"syscall"
	"testing"
	"unsafe"
)

// The events go to a pipe in place of /dev/uinput.
func TestEvents(t *testing.T) {
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = syscall.Close(p[0]), syscall.Close(p[1]) }()
	mouse, keyboard := &Mouse{device{p[1]}}, &Keyboard{device{p[1]}}
	for _, c := range []struct {
		name string
		do   func() error
		want []event
	}{
		{"move", func() error { return mouse.Move(5, -2, 0) }, []event{{kind: evRel, code: relX, value: 5}, {kind: evRel, code: relY, value: -2}, {}}},
		{"wheel", func() error { return mouse.Move(0, 0, -1) },
			[]event{{kind: evRel, code: relWheel, value: -1}, {kind: evRel, code: relWheelHiRes, value: -120}, {}}},
		{"down", func() error { return mouse.Button(ButtonRight, true) }, []event{{kind: evKey, code: 0x111, value: 1}, {}}},
		{"up", func() error { return keyboard.Key(30, false) }, []event{{kind: evKey, code: 30}, {}}},
	} {
		if err := c.do(); err != nil {
			t.Fatal(err)
		}
		got := make([]event, 8)
		size := int(unsafe.Sizeof(event{}))
		n, err := syscall.Read(p[0], unsafe.Slice((*byte)(unsafe.Pointer(&got[0])), 8*size))
		if err != nil {
			t.Fatal(err)
		}
		if got = got[:n/size]; !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
