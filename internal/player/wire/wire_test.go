package wire

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/messages.txt again")

const file = "testdata/messages.txt"

// The examples. Each value has its own number, so that a swap of two
// fields shows.
var (
	messages = []Message{
		Hello{Version: Version, Caps: CapTouch | CapHardKeys | CapIR | CapVibrate, Width: 240, Height: 320, Battery: 87, OnPower: true, Shown: 5, First: 9, Millis: 0x0b0a},
		Want{Ref: 21, ID: 0x11223344, First: 20, Count: 16},
		Event{Seq: 7, Age: 3, Kind: Tap, Code: 0x0162, Page: 0xa1b2c3d4, Touch: 12, Millis: 0x0f0e},
		Pointer{Seq: 0x0201, Buttons: 1, Taps: 4, Holds: 5, X: 0x0706, Y: 0x0908, Wheel: 0xff, Pan: 0xfe, Millis: 0x0d0c},
		Tilt{Seq: 2, Keys: 0x0403, Fingers: [2]Finger{{5, 8}, {6, 9}}, Right: 0x106, Up: -2, Out: -512, Millis: 0x0d0c},
		Root{Gen: 6, Book: 0x55667788, Next: 10},
		Part{Ref: 21, Index: 2, Last: 5, Bytes: []byte{1, 2, 3, 4}},
		Ack{Next: 11},
		Feedback{Seq: 2, Buzz: BuzzFail},
		Sticks{X: 3, Y: -4, ThumbX: -5, ThumbY: 6, Lit: 7},
	}
	blocks = []interface{ Bytes() []byte }{
		Book{Turn: 3, Open: 1, Keys: 0x01020304, Flags: Stay, Pages: []ID{0x11121314, 0x21222324}},
		Page{Name: 2, Hold: 50, HoldFrom: 10, BlinkOn: 30, BlinkOff: 20, Lap: 40, Top: 160, Bar: 26, Height: 480, Title: 0x31323334, Items: []Item{
			{Face: 0x41424344, X: 2, Y: 122, Touch: 1},
			{Face: 0x51525354, Alt: 0x61626364, Track: 0x65666768, X: 122, Y: 362, Touch: 2, Motion: Lap | Holdable | Thumb, Ring: 5},
		}},
		Face{Width: 116, Height: 114, Shapes: []Placed{{Shape: 0x71727374, X: -8, Y: 900, Color: 0xf79e, Alpha: 200}}},
		Keys{{Code: 116, Flags: KeyLong, Hold: 50}, {Code: 412, Flags: KeyShort | KeyRepeats, Hold: 25, Protocol: IRSky, Frames: 3, Signal: 0x0081683}},
	}
)

func examples() string {
	var b strings.Builder
	b.WriteString("# Examples of each message (session 0x5a) and block, for Go and Zig. Write again: go test ./internal/player/wire -update\n")
	name := func(v any) string { return strings.ToLower(reflect.TypeOf(v).Name()) }
	for _, m := range messages {
		fmt.Fprintf(&b, "%s %x\n", name(m), Encode(0x5a, m))
	}
	for _, v := range blocks {
		fmt.Fprintf(&b, "%s %x %08x\n", name(v), v.Bytes(), uint32(IDOf(v.Bytes())))
	}
	return b.String()
}

func TestExamples(t *testing.T) {
	want := examples()
	if *update {
		if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s has\n%s\nwant\n%s", file, got, want)
	}
}

func TestDecode(t *testing.T) {
	for _, m := range messages {
		frame := Encode(0x5a, m)
		if _, isPart := m.(Part); !isPart && len(frame) > 15 {
			t.Errorf("%T has %d bytes: too many for the radio", m, len(frame))
		}
		session, got, err := Decode(frame)
		if _, isPart := m.(Part); isPart {
			session += 0x5a
		}
		if err != nil || session != 0x5a || !reflect.DeepEqual(got, m) {
			t.Errorf("%x is %#v, %v, want %#v", frame, got, err, m)
		}
		if _, isPart := m.(Part); isPart {
			continue
		}
		for _, bad := range [][]byte{frame[:len(frame)-1], append(append([]byte{}, frame...), 0)} {
			if _, _, err := Decode(bad); err == nil {
				t.Errorf("no error for %x", bad)
			}
		}
	}
	full := Encode(1, Part{Bytes: make([]byte, PartSize)})
	if len(full) != MaxFrame {
		t.Errorf("a full part has %d bytes", len(full))
	}
	for _, bad := range [][]byte{nil, {1}, {9, 1}, {0x82, 1, 2}, append(full, 0)} {
		if _, _, err := Decode(bad); err == nil {
			t.Errorf("no error for %x", bad)
		}
	}
}

func TestParse(t *testing.T) {
	parse := func(like any, b []byte) (any, error) {
		switch like.(type) {
		case Book:
			return ParseBook(b)
		case Page:
			return ParsePage(b)
		case Face:
			return ParseFace(b)
		default:
			return ParseKeys(b)
		}
	}
	for _, v := range blocks {
		b := v.Bytes()
		got, err := parse(v, b)
		if err != nil || !reflect.DeepEqual(got, v) {
			t.Errorf("%x is %#v, %v, want %#v", b, got, err, v)
		}
		for n := range b {
			if _, err := parse(v, b[:n]); err == nil {
				t.Errorf("no error for %d bytes of %T", n, v)
			}
		}
	}
	if id, _ := hex.DecodeString("61"); IDOf(id) != 0xe40c292c { // the known FNV-1a of "a"
		t.Error("the id is not FNV-1a")
	}
}

func FuzzDecode(f *testing.F) {
	f.Fuzz(func(_ *testing.T, b []byte) {
		_, _, _ = Decode(b)
		_, _ = ParseBook(b)
		_, _ = ParsePage(b)
		_, _ = ParseFace(b)
		_, _ = ParseKeys(b)
	})
}
