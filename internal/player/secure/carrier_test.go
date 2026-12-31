package secure_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
)

// tap keeps the frames that one side sends, as somebody nearby does.
type tap struct {
	link.Carrier
	sent *[][]byte
}

func (t tap) Send(f []byte) error {
	*t.sent = append(*t.sent, bytes.Clone(f))
	return t.Carrier.Send(f)
}

// side is one end, with the frames that it got.
type side struct {
	link.Carrier
	got  [][]byte
	done chan struct{}
}

func read(c link.Carrier) *side {
	s := &side{Carrier: c, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		for f := range c.Receive() {
			if f != nil {
				s.got = append(s.got, f)
			}
		}
	}()
	return s
}

func (s *side) stop() {
	if s != nil {
		_ = s.Close()
		<-s.done
	}
}

type rig struct {
	t             *testing.T
	clk           *clock.Fake
	net           *playertest.Net
	store         *playertest.Memory
	flash         *playertest.Flash
	pairs         bool
	tally, player *side
	up, down      [][]byte // the frames on their way to tally and to the player
	logs          []string
}

func newRig(t *testing.T, f playertest.Faults) *rig {
	clk := clock.NewFake(time.Unix(0, 0)) // the clock of the remote is wrong
	r := &rig{t: t, clk: clk, net: playertest.NewNet(clk, 1, f), store: &playertest.Memory{}, flash: &playertest.Flash{}, pairs: true}
	r.startTally()
	r.startPlayer()
	t.Cleanup(func() { r.tally.stop(); r.player.stop() })
	return r
}

func (r *rig) startTally() {
	r.tally.stop()
	cable := ""
	if r.pairs {
		cable = "the cable"
	}
	r.tally = read(secure.New(playertest.Cable(tap{r.net.Tally(), &r.down}, cable), r.store, r.clk, func(s string) { r.logs = append(r.logs, s) }))
}

func (r *rig) startPlayer() {
	r.player.stop()
	r.player = read(playertest.NewSecure(tap{r.net.Player(), &r.up}, r.clk, r.flash, r.pairs))
}

var (
	hello = wire.Encode(1, wire.Hello{Version: wire.Version})
	root  = wire.Encode(2, wire.Root{Gen: 1, Book: 5, Next: 1})
)

// talk sends a Hello until tally has it, and the answer until the player
// has it. It gives the time that this takes, or false after 5 s.
func (r *rig) talk() (time.Duration, bool) {
	r.tally.got, r.player.got = nil, nil
	start := r.clk.Now()
	for n := range 5000 {
		if n%50 == 0 {
			_ = r.player.Send(hello)
		}
		r.clk.Advance(time.Millisecond)
		if len(r.tally.got) > 0 && n%10 == 0 {
			_ = r.tally.Send(root)
		}
		if len(r.tally.got) > 0 && len(r.player.got) > 0 {
			if !bytes.Equal(r.tally.got[0], hello) || !bytes.Equal(r.player.got[0], root) {
				r.t.Fatalf("got % x and % x", r.tally.got, r.player.got)
			}
			return r.clk.Now().Sub(start), true
		}
	}
	return 0, false
}

func (r *rig) mustTalk(what string) time.Duration {
	r.t.Helper()
	d, ok := r.talk()
	if !ok {
		r.t.Fatalf("%s: no answer; log %q", what, r.logs)
	}
	return d
}

var good = playertest.Faults{Delay: time.Millisecond}

// The frames of the first contact, of a start and of a session that goes on.
func TestHandshake(t *testing.T) {
	r := newRig(t, good)
	kinds := func() string {
		s := ""
		for _, f := range r.up {
			s += map[byte]string{0x21: "O"}[f[0]]
		}
		for _, f := range r.down {
			s += map[byte]string{0x22: "a", 0x23: "p"}[f[0]]
		}
		r.up, r.down = nil, nil
		return s
	}
	for _, c := range []struct {
		name  string
		first func()
		want  string
	}{
		{"the first contact", func() {}, "OOpa"},
		{"the same session", func() { r.clk.Advance(time.Second) }, ""},
		{"after a silence", func() { r.clk.Advance(time.Hour) }, "Oa"},
		{"the player starts again", r.startPlayer, "Oa"},
		{"tally starts again", r.startTally, "Oa"},
	} {
		c.first()
		d := r.mustTalk(c.name)
		if got := kinds(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		t.Log(c.name, d)
	}
}

// Each frame of the handshake can get lost.
func TestLostHandshake(t *testing.T) {
	for _, loss := range []float64{0.2, 0.5} {
		r := newRig(t, playertest.Faults{Loss: loss, Repeat: 0.3, Delay: 2 * time.Millisecond, Jitter: 20 * time.Millisecond})
		for n := range 60 {
			r.mustTalk("a bad net")
			switch n % 4 {
			case 0:
				r.startPlayer()
			case 1:
				r.startTally()
			case 2: // both, and the flash is empty
				r.clk.Advance(time.Minute) // until the next new key
				r.flash = &playertest.Flash{}
				r.startTally()
				r.startPlayer()
			}
		}
	}
}

// Without the key there is no session, and a radio never gives a key.
func TestWrongKey(t *testing.T) {
	for name, key := range map[string]*secure.Key{"no key": nil, "another key": {1, 2, 3}} {
		r := newRig(t, good)
		r.mustTalk("the cable")
		r.pairs = false
		r.flash = &playertest.Flash{Key: key}
		kept := *r.store.Key
		r.startTally()
		r.startPlayer()
		r.down = nil
		if _, ok := r.talk(); ok || len(r.tally.got)+len(r.player.got) > 0 {
			t.Errorf("%s: a session", name)
		}
		if len(r.down) != 0 || *r.store.Key != kept {
			t.Errorf("%s: tally answers % x", name, r.down)
		}
		if n := strings.Count(strings.Join(r.logs, "\n"), "connect it with the cable"); n != 1 {
			t.Errorf("%s: log %q", name, r.logs)
		}
		// The cable brings a new key, never an old one.
		r.pairs = true
		r.startTally()
		r.startPlayer()
		r.mustTalk("the cable again")
		if *r.store.Key == kept || *r.flash.Key != *r.store.Key {
			t.Errorf("%s: the key is not new", name)
		}
	}
}

// A key that tally cannot keep is not used.
func TestStoreFails(t *testing.T) {
	r := newRig(t, good)
	r.store.Fail = errors.New("no space")
	if _, ok := r.talk(); ok {
		t.Error("a session with a key that tally forgets")
	}
	r.store.Fail = nil
	r.clk.Advance(time.Minute)
	r.mustTalk("space again")
	if s := strings.Join(r.logs, "\n"); strings.Count(s, "cannot write") != 1 {
		t.Errorf("log %q", r.logs)
	}
}

// Somebody repeats each frame of the past, to both sides, and the player
// has no random number. No key comes twice: the Hello is always the same
// and always the first frame of a session, so the same key and nonce would
// give the same sealed frame.
func TestReplayedHandshakes(t *testing.T) {
	r := newRig(t, good)
	r.mustTalk("pair")
	r.pairs = false // a radio
	other := func(to link.Carrier, frames [][]byte) {
		for _, f := range slices.Clone(frames) {
			if c, ok := to.(tap); ok {
				_ = c.Carrier.Send(f)
			}
		}
		r.clk.Advance(5 * time.Millisecond)
	}
	fromTally, fromPlayer := tap{r.net.Tally(), nil}, tap{r.net.Player(), nil}
	r.startTally()
	r.startPlayer()
	for n := range 30 {
		if n%3 == 0 {
			r.startPlayer()
		}
		if n%5 == 0 {
			r.startTally()
		}
		r.tally.got, r.player.got = nil, nil
		other(fromPlayer, r.up)
		_ = r.player.Send(hello)
		other(fromTally, r.down)
		other(fromPlayer, r.up[:len(r.up)-1])
		if len(r.tally.got) > 1 || len(r.player.got) > 0 {
			t.Fatalf("round %d: repeated frames open: % x, % x", n, r.tally.got, r.player.got)
		}
		r.mustTalk("after the repeats")
	}
	seen := map[string]bool{}
	sealed := 0
	for _, f := range r.up {
		if f[0]&0x80 != 0 {
			sealed++
			if seen[string(f)] {
				t.Errorf("% x goes twice", f)
			}
			seen[string(f)] = true
		}
	}
	if sealed < 30 {
		t.Errorf("only %d sealed frames", sealed)
	}
}

func TestOldProgram(t *testing.T) {
	r := newRig(t, good)
	for range 3 {
		_ = tap{r.net.Player(), &r.up}.Send(hello[:12]) // the size of its version
		r.clk.Advance(5 * time.Millisecond)
	}
	if len(r.tally.got) != 0 || len(r.logs) != 1 || !strings.Contains(r.logs[0], "does not encrypt") {
		t.Errorf("got % x, log %q", r.tally.got, r.logs)
	}
}

func TestFile(t *testing.T) {
	f := secure.File(filepath.Join(t.TempDir(), "state", "remote-sofa.key"))
	if k, err := f.Load(); k != nil || err != nil {
		t.Errorf("no file gives %v, %v", k != nil, err)
	}
	for _, want := range []secure.Key{{1, 2, 3}, {4}} {
		if err := f.Save(want); err != nil {
			t.Fatal(err)
		}
		if k, err := f.Load(); err != nil || *k != want {
			t.Errorf("another key, %v", err)
		}
	}
	if s, err := os.Stat(string(f)); err != nil || s.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", s.Mode(), err)
	}
	for _, bad := range []string{"", "00", strings.Repeat("zz", 16)} {
		if err := os.WriteFile(string(f), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if k, err := f.Load(); k != nil || err == nil {
			t.Errorf("%q is a key", bad)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(string(f)), ".*")); len(left) > 0 {
		t.Errorf("files left: %v", left)
	}
}
