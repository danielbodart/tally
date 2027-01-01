package secure

import (
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
)

var update = flag.Bool("update", false, "write testdata/frames.txt again")

// fields gives the words of each line of a file that is not a comment.
func fields(t *testing.T, file string) (out [][]string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(b)) {
		if l[0] != '#' {
			out = append(out, strings.Fields(l))
		}
	}
	return out
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.TrimPrefix(s, "-"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAscon(t *testing.T) {
	lines := fields(t, "testdata/ascon.txt")
	if len(lines) != 33 {
		t.Errorf("%d vectors", len(lines))
	}
	random := fields(t, "testdata/ascon-random.txt")
	if len(random) != 65 {
		t.Errorf("%d random vectors", len(random))
	}
	lines = append(lines, random...)
	for _, l := range lines {
		key, nonce, plain, sealed := [16]byte(unhex(t, l[0])), [16]byte(unhex(t, l[1])), unhex(t, l[2]), unhex(t, l[3])
		out := make([]byte, len(plain))
		tag := ascon(&key, &nonce, out, plain, false)
		if got := append(bytes.Clone(out), tag[:]...); !bytes.Equal(got, sealed) {
			t.Errorf("%x is %x, want %x", plain, got, sealed)
		}
		if got := ascon(&key, &nonce, out, out, true); got != tag || !bytes.Equal(out, plain) {
			t.Errorf("%x opens to %x", sealed, out)
		}
	}
}

func filled(from byte) (b [32]byte) {
	for i := range b {
		b[i] = from + byte(i)
	}
	return b
}

// The values of testdata/frames.txt.
var (
	exampleKey    = Key(filled(0x10))
	playerPrivate = filled(0x30) // the X25519 keys that are random in a real handshake
	tallyPrivate  = filled(0x50)
	exampleHello  = wire.Encode(0x5a, wire.Hello{Version: wire.Version, Caps: 15, Width: 240, Height: 320, Battery: 87, OnPower: true, Shown: 5, First: 9, Millis: 0x0b0a})
	examplePart   = wire.Encode(0x5a, wire.Part{Ref: 21, Index: 2, Last: 5, Bytes: []byte("0123456789ab")})
	exampleAck    = wire.Encode(0x5a, wire.Ack{Next: 11})
	counters      = []uint64{0, 1, round - 1, round, 1<<32 + 5}
)

func exampleHandshake() (o *Opening, answer [][]byte, down Sender, up Receiver) {
	o = open(exampleKey, wire.Version, bytes.NewReader(playerPrivate[:]))
	w := whole{cut: openCut}
	for _, f := range o.Frames {
		if m := w.add(f); m != nil {
			_, answer, down, up, _ = accept(exampleKey, m, bytes.NewReader(tallyPrivate[:]))
		}
	}
	return o, answer, down, up
}

func examples() string {
	var b strings.Builder
	b.WriteString("# A session, for Go and Zig: the key, the X25519 private keys of the player and of tally, the frames of the handshake,\n" +
		"# and sealed frames: up is to tally, with the counter, the frame and the sealed one.\n" +
		"# Write again: go test ./internal/player/secure -update\n")
	line := func(name string, v []byte) { fmt.Fprintf(&b, "%s %x\n", name, v) }
	line("key", exampleKey[:])
	line("player", playerPrivate[:])
	line("tally", tallyPrivate[:])
	o, answer, down, up := exampleHandshake()
	for _, m := range []struct {
		name   string
		frames [][]byte
	}{{"pair", pairCut.frames(exampleKey[:])}, {"open", o.Frames}, {"accept", answer}} {
		for _, f := range m.frames {
			line(m.name, f)
		}
	}
	for _, n := range counters {
		seal := func(name string, key sealKey, f []byte) {
			s := Sender{key: key, next: n}
			fmt.Fprintf(&b, "%s %d %x %x\n", name, n, f, s.Seal(f))
		}
		seal("up", up.key, exampleHello)
		seal("down", down.key, examplePart)
		seal("down", down.key, exampleAck)
	}
	return b.String()
}

func TestExamples(t *testing.T) {
	const file = "testdata/frames.txt"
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

// ends gives a session with its two ends.
func ends() (toPlayer *Sender, player *Receiver, toTally *Sender, tally *Receiver) {
	o, answer, down, up := exampleHandshake()
	for _, f := range answer {
		if s, r, ok := o.Accepted(f); ok {
			return &down, r, s, &up
		}
	}
	panic("no session")
}

func TestSizes(t *testing.T) {
	s, _, _, _ := ends()
	o, answer, _, _ := exampleHandshake()
	frames := append(append(pairCut.frames(exampleKey[:]), o.Frames...), answer...)
	for _, f := range [][]byte{examplePart, wire.Encode(1, wire.Pointer{}), wire.Encode(1, wire.Hello{})} {
		frames = append(frames, s.Seal(f))
	}
	for _, f := range frames {
		if len(f) > link.MaxFrame {
			t.Errorf("%d bytes: %x", len(f), f)
		}
	}
}

func TestTampered(t *testing.T) {
	down, player, up, tally := ends()
	for _, c := range []struct {
		to    *Receiver
		b     []byte
		frame []byte
	}{{player, down.Seal(examplePart), examplePart}, {player, down.Seal(exampleAck), exampleAck}, {tally, up.Seal(exampleHello), exampleHello}} {
		for bit := range len(c.b) * 8 {
			bad := bytes.Clone(c.b)
			bad[bit/8] ^= 1 << (bit % 8)
			if f, ok := c.to.Open(bad); ok {
				t.Errorf("bit %d of %x opens to %x", bit, c.b, f)
			}
		}
		for n := range c.b {
			if _, ok := c.to.Open(c.b[:n]); ok {
				t.Errorf("%d bytes of %x open", n, c.b)
			}
		}
		if _, ok := c.to.Open(append(bytes.Clone(c.b), 0)); ok {
			t.Error("a longer frame opens")
		}
		if f, ok := c.to.Open(c.b); !ok || !bytes.Equal(f, c.frame) {
			t.Errorf("%x opens to %x, want %x", c.b, f, c.frame)
		}
	}
	// An empty message, from somebody with the key.
	empty := append([]byte{formMessage, 50}, make([]byte, tagSize)...)
	tag := ascon((*[16]byte)(&up.key), nonce(formMessage, 50), nil, nil, false)
	copy(empty[head:], tag[:])
	if _, ok := tally.Open(empty); ok {
		t.Error("an empty message opens")
	}
	// A frame does not open in the other direction.
	if _, ok := tally.Open(down.Seal(exampleAck)); ok {
		t.Error("tally takes its own frame")
	}
}

func TestReplayAndOrder(t *testing.T) {
	s, r, _, _ := ends()
	var b [][]byte
	for range 100 {
		b = append(b, s.Seal(exampleAck))
	}
	open := func(n int, want bool) {
		t.Helper()
		if _, ok := r.Open(b[n]); ok != want {
			t.Errorf("frame %d: %v, want %v", n, ok, want)
		}
	}
	for _, n := range []int{0, 3, 2, 1} {
		open(n, true)
	}
	for n := range 4 {
		open(n, false)
	}
	open(70, true)
	open(7, true) // the last place of the window
	open(6, false)
	open(5, false)
	open(70, false)
	open(99, true)
	open(70, false)
	open(7, false)
	open(98, true)
	open(98, false)
}

// The 14 bits of the counter go round, and a gap of nearly half a round
// does no harm.
func TestCounterGoesRound(t *testing.T) {
	s, r, _, _ := ends()
	for n := uint64(0); n < 5*round; n += round/2 - 7 {
		s.next = n
		b := s.Seal(exampleAck)
		if _, ok := r.Open(b); !ok || r.top != n+1 {
			t.Fatalf("frame %d: %v, top %d", n, ok, r.top)
		}
		if _, ok := r.Open(b); ok {
			t.Fatalf("frame %d opens again", n)
		}
	}
	for _, c := range []struct{ top, low, want uint64 }{{0, 0, 0}, {0, round - 1, round - 1}, {5, round - 1, round - 1},
		{round, round - 1, round - 1}, {round - 1, 1, round + 1}, {3 * round, 5, 3*round + 5}, {round + round/2, 0, 2 * round}} {
		if got := nearest(c.top, c.low); got != c.want {
			t.Errorf("nearest(%d, %d) is %d, want %d", c.top, c.low, got, c.want)
		}
	}
}

func FuzzOpen(f *testing.F) {
	s, _, _, _ := ends()
	f.Add(s.Seal(examplePart))
	o, answer, _, _ := exampleHandshake()
	for _, b := range append(append(pairCut.frames(exampleKey[:]), o.Frames...), answer...) {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_, player, _, tally := ends()
		before := *player
		if _, ok := player.Open(b); !ok && *player != before {
			t.Error("a wrong frame changes the receiver")
		}
		tally.Open(b)
		o, answer, _, _ := exampleHandshake()
		for _, c := range []cut{openCut, acceptCut, pairCut} {
			(&whole{cut: c}).add(b)
		}
		if _, _, ok := o.Accepted(b); ok {
			t.Error("one frame is a whole answer")
		}
		accept(exampleKey, b, nil)
		opened := false // a wrong frame can spoil one answer, but it does not end the handshake
		for _, f := range append(slices.Clone(answer), answer...) {
			_, _, ok := o.Accepted(f)
			opened = opened || ok
		}
		if !opened {
			t.Error("the right answer opens nothing")
		}
	})
}
