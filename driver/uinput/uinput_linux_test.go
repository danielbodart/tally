//go:build amd64 || arm64 || arm || 386 || riscv64

package uinput

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	gamepad := &Gamepad{device{p[1]}, []uint16{0x130, 0x131}}
	for _, c := range []struct {
		name string
		do   func() error
		want []event
	}{
		{"move", func() error { return mouse.Move(5, -2, 0, 0) }, []event{{kind: evRel, code: relX, value: 5}, {kind: evRel, code: relY, value: -2}, {}}},
		{"wheel", func() error { return mouse.Move(0, 0, -1, 0) },
			[]event{{kind: evRel, code: relWheel, value: -1}, {kind: evRel, code: relWheelHiRes, value: -120}, {}}},
		{"down", func() error { return mouse.Button(ButtonRight, true) }, []event{{kind: evKey, code: 0x111, value: 1}, {}}},
		{"up", func() error { return keyboard.Key(30, false) }, []event{{kind: evKey, code: 30}, {}}},
		{"gamepad", func() error { return gamepad.Set(PadState{Buttons: 2, X: -9, HatY: 1}) },
			[]event{{kind: evAbs, code: absX, value: -9}, {kind: evAbs, code: absY}, {kind: evAbs, code: absRX}, {kind: evAbs, code: absRY}, {kind: evAbs, code: absHatX}, {kind: evAbs, code: absHatY, value: 1},
				{kind: evKey, code: 0x130}, {kind: evKey, code: 0x131, value: 1}, {}}},
	} {
		if err := c.do(); err != nil {
			t.Fatal(err)
		}
		got := make([]event, 16)
		size := int(unsafe.Sizeof(event{}))
		n, err := syscall.Read(p[0], unsafe.Slice((*byte)(unsafe.Pointer(&got[0])), len(got)*size))
		if err != nil {
			t.Fatal(err)
		}
		if got = got[:n/size]; !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The kernel makes a gamepad that systems know as one. It exists for a
// moment only. Without access to /dev/uinput, the test does nothing.
func TestTheKernelMakesAGamepad(t *testing.T) {
	const name = "tally test gamepad"
	g, err := OpenGamepad(name, []uint16{0x130, 0x131}, 32767)
	if err != nil {
		t.Skip(err)
	}
	node := func() string {
		names, _ := filepath.Glob("/sys/class/input/event*/device/name")
		for _, n := range names {
			if b, _ := os.ReadFile(n); strings.TrimSpace(string(b)) == name {
				return filepath.Dir(n)
			}
		}
		return ""
	}
	dir := node()
	if err := g.Set(PadState{X: -32767, HatX: 1, Buttons: 1}); err != nil {
		t.Error(err)
	}
	if dir == "" {
		t.Error("there is no device")
	}
	// The bits of the event types, the axes and the movements: a movement
	// would make it a mouse.
	for file, want := range map[string]string{"ev": "b", "abs": "3001b", "rel": "0"} {
		b, err := os.ReadFile(filepath.Join(dir, "capabilities", file))
		if got := strings.TrimSpace(string(b)); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", file, got, err, want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "capabilities", "key")); !strings.HasPrefix(string(b), "3000000000000 ") {
		t.Errorf("the buttons: %q", b)
	}
	if err := g.Close(); err != nil {
		t.Error(err)
	}
	if node() != "" {
		t.Error("the device is still there")
	}
}
