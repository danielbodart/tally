package update_test

import (
	"bytes"
	"compress/flate"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/update"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/internal/player/wire/frozen"
)

type side struct {
	link.Carrier
	got  [][]byte
	done chan struct{}
}

func read(t *testing.T, c link.Carrier) *side {
	s := &side{Carrier: c, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		for f := range c.Receive() {
			if f != nil {
				s.got = append(s.got, f)
			}
		}
	}()
	t.Cleanup(func() { _ = c.Close(); <-s.done })
	return s
}

type rig struct {
	clk           *clock.Fake
	tally, player *side
	logs          []string
}

func newRig(t *testing.T, program *update.Program, version byte, f playertest.Faults) *rig {
	r := &rig{clk: clock.NewFake(time.Unix(0, 0))}
	log := func(s string) { r.logs = append(r.logs, s) }
	net := playertest.NewNet(r.clk, 1, f)
	r.tally = read(t, update.Over(secure.New(playertest.Cable(net.Tally(), "the cable"), &playertest.Memory{}, r.clk, log), program, log))
	r.player = read(t, playertest.NewSecure(net.Player(), r.clk, &playertest.Flash{Version: version}, true))
	return r
}

// ask sends a frame until an answer comes that is right.
func (r *rig) ask(t *testing.T, b []byte, right func(frozen.Message) bool) {
	t.Helper()
	for n := range 20000 {
		if n%30 == 0 {
			_ = r.player.Send(b)
		}
		r.clk.Advance(time.Millisecond)
		got := r.player.got
		r.player.got = nil
		for _, f := range got {
			if m, err := frozen.Decode(f); err == nil && right(m) {
				return
			}
		}
	}
	t.Fatalf("no answer to % x; log %q", b, r.logs)
}

func (r *rig) offer(t *testing.T, h frozen.Have) (o frozen.Offer) {
	t.Helper()
	r.ask(t, h.Encode(), func(m frozen.Message) (ok bool) { o, ok = m.(frozen.Offer); return ok })
	return o
}

// A program goes over a bad link, also to a remote with another version of
// the messages. That one gets nothing else, and gives nothing else.
func TestUpdate(t *testing.T) {
	program := make([]byte, 5000)
	rnd := rand.New(rand.NewPCG(1, 1))
	for i := range program {
		program[i] = byte(rnd.IntN(16))
	}
	p, err := update.Pack(program)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []byte{wire.Version, wire.Version - 1, wire.Version + 1} {
		r := newRig(t, p, version, playertest.Faults{Loss: 0.1, Repeat: 0.1, Delay: time.Millisecond, Jitter: 3 * time.Millisecond})
		o := r.offer(t, frozen.Have{State: frozen.Ready, Runs: frozen.Sum{1}})
		if int(o.Size) != len(program) {
			t.Fatalf("%+v", o)
		}
		var file []byte
		for i := 0; len(file) < int(o.File); i++ {
			r.ask(t, frozen.Need{First: uint16(i), Count: 1}.Encode(), func(m frozen.Message) bool {
				c, ok := m.(frozen.Chunk)
				if ok = ok && int(c.Index) == i; ok {
					file = append(file, c.Bytes...)
				}
				return ok
			})
		}
		got, err := io.ReadAll(flate.NewReader(bytes.NewReader(file[32:])))
		if err != nil || !bytes.Equal(got, program) || !bytes.Equal(file[:6], o.Program[:]) {
			t.Errorf("version %d: a wrong program: %v", version, err)
		}
		_ = r.player.Send(frozen.Need{First: 0xffff, Count: 255}.Encode()) // behind the end
		r.player.got = nil
		for range 50 {
			_ = r.player.Send(wire.Encode(1, wire.Hello{Version: version}))
			_ = r.tally.Send(wire.Encode(2, wire.Ack{Next: 1}))
			r.clk.Advance(5 * time.Millisecond)
		}
		mine := slices.ContainsFunc(r.player.got, func(b []byte) bool { return !frozen.Is(b) })
		if same := version == wire.Version; same != (len(r.tally.got) > 0) || same != mine {
			t.Errorf("version %d: tally got % x, the remote % x", version, r.tally.got, r.player.got)
		}
	}
}

func TestLog(t *testing.T) {
	p, err := update.Pack([]byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, p, 0, playertest.Faults{Delay: time.Millisecond})
	ours, old := r.offer(t, frozen.Have{}).Program, frozen.Sum{0xab, 0xcd, 0xef, 1}
	for _, c := range []struct {
		have frozen.Have
		want string
	}{
		{frozen.Have{State: frozen.Ready, Runs: old}, "the remote runs the program abcdef01: an update to " + p.String() + " starts"},
		{frozen.Have{State: frozen.Power, Runs: old}, "battery"},
		{frozen.Have{State: frozen.Waits, Runs: old}, "display is off"},
		{frozen.Have{State: frozen.Kept, Runs: old}, "a person installed the program abcdef01"},
		{frozen.Have{State: 77, Runs: old}, "display is off"},
		{frozen.Have{State: frozen.Failed, Runs: old}, "could not store"},
		{frozen.Have{State: frozen.Ready, Runs: old, Refused: ours}, "did not work on the remote, which stays with abcdef01"},
		{frozen.Have{State: frozen.Ready, Runs: ours}, "runs the program of this tally"},
	} {
		n := len(r.logs)
		r.offer(t, c.have)
		r.offer(t, c.have)
		if len(r.logs) != n+1 || !strings.Contains(r.logs[len(r.logs)-1], c.want) {
			t.Errorf("%+v: log %q, want one more line with %q", c.have, r.logs, c.want)
		}
	}
}

// A tally with no program answers too, so the remote stops asking.
func TestNoProgram(t *testing.T) {
	r := newRig(t, nil, 0, playertest.Faults{Delay: time.Millisecond})
	if o := r.offer(t, frozen.Have{State: frozen.Ready}); o != (frozen.Offer{}) {
		t.Errorf("%+v", o)
	}
	for _, size := range []int{0, 1<<20 + 1} {
		if _, err := update.Pack(make([]byte, size)); err == nil {
			t.Errorf("a program of %d bytes", size)
		}
	}
}
