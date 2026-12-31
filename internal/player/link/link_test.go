package link_test

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/wire"
)

// rig is tally and a player with a net between them.
type rig struct {
	t      *testing.T
	clk    *clock.Fake
	net    *playertest.Net
	tally  *link.Session
	player *playertest.Player
	outs   []link.Output
	stop   [2]func() // of tally and of the player
}

func newRig(t *testing.T, seed uint64, f playertest.Faults) *rig {
	clk := clock.NewFake(time.Unix(1000, 0))
	r := &rig{t: t, clk: clk, net: playertest.NewNet(clk, seed, f), stop: [2]func(){func() {}, func() {}}}
	r.startTally(1)
	r.startPlayer(1)
	t.Cleanup(func() { r.stop[0](); r.stop[1]() })
	return r
}

func run(f func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f(ctx) }()
	return func() { cancel(); <-done }
}

func (r *rig) startTally(id byte) {
	r.stop[0]()
	r.tally = link.New(r.net.Tally(), r.clk, id, func(o link.Output) { r.outs = append(r.outs, o) })
	r.stop[0] = run(r.tally.Run)
}

func (r *rig) startPlayer(id byte) {
	r.stop[1]()
	r.player = playertest.New(r.net.Player(), r.clk, id)
	r.stop[1] = run(r.player.Run)
}

// until moves the clock until ok. It gives the time that this takes.
func (r *rig) until(what string, ok func() bool) time.Duration {
	r.t.Helper()
	start := r.clk.Now()
	for !ok() {
		r.clk.Advance(time.Millisecond)
		if r.clk.Now().Sub(start) > 2*time.Minute {
			r.t.Fatalf("never: %s", what)
		}
	}
	return r.clk.Now().Sub(start)
}

func (r *rig) shows(id wire.ID) func() bool {
	return func() bool { return r.player.Book() == id }
}

// outputs gives the outputs of one type.
func outputs[T link.Output](r *rig) []T {
	var out []T
	for _, o := range r.outs {
		if v, ok := o.(T); ok {
			out = append(out, v)
		}
	}
	return out
}

// testBook makes a book of two pages with n faces, each with a shape of
// its own and a shape that all books share.
func testBook(number uint32, n int) (wire.ID, link.Blocks) {
	blocks := link.Blocks{}
	add := func(b []byte) wire.ID {
		id := wire.IDOf(b)
		blocks[id] = b
		return id
	}
	shape := func(size int, seed uint32) wire.ID {
		b := make([]byte, size)
		for i := range b {
			b[i] = byte(uint32(i) * seed)
		}
		return add(binary.LittleEndian.AppendUint32(b, seed))
	}
	b := wire.Book{Keys: add(wire.Keys{{Code: 1, Flags: wire.KeyShort}}.Bytes())}
	for name := range byte(2) {
		p := wire.Page{Name: name}
		for i := range n {
			f := wire.Face{Width: 60, Height: 60, Shapes: []wire.Placed{{Shape: shape(100, 1)}, {Shape: shape(30+i*20, number*100+uint32(i))}}}
			p.Items = append(p.Items, wire.Item{Face: add(f.Bytes()), Touch: byte(i + 1)})
		}
		b.Pages = append(b.Pages, add(p.Bytes()))
	}
	return add(b.Bytes()), blocks
}

func faults(loss float64) playertest.Faults {
	return playertest.Faults{Loss: loss, Repeat: 0.1, Delay: 2 * time.Millisecond, Jitter: 20 * time.Millisecond}
}

func TestBookComesOverABadNet(t *testing.T) {
	for _, loss := range []float64{0, 0.15, 0.5} {
		for seed := range uint64(5) {
			t.Run(fmt.Sprintf("%v/%d", loss, seed), func(t *testing.T) {
				r := newRig(t, seed, faults(loss))
				id, blocks := testBook(1, 8)
				r.tally.Show(id, blocks)
				r.until("the book shows", r.shows(id))
				r.until("the keys come", func() bool { return len(r.player.Keys()) == 1 })
				if n := len(outputs[link.Connected](r)); n != 1 {
					t.Errorf("%d times connected", n)
				}
			})
		}
	}
}

// A book that changes while the player still loads the last one: the
// player shows only whole books, in order, and ends with the newest.
func TestBookChangesInALoad(t *testing.T) {
	for _, loss := range []float64{0, 0.15, 0.5} {
		r := newRig(t, 7, faults(loss))
		var ids []wire.ID
		for i := range uint32(300) { // more than the numbers of a Gen
			id, blocks := testBook(i, 4)
			ids = append(ids, id)
			r.tally.Show(id, blocks)
			r.clk.Advance(time.Duration(i%60) * time.Millisecond)
		}
		r.until("the newest book shows", r.shows(ids[len(ids)-1]))
		at := -1
		for _, id := range r.player.History() {
			i := slices.Index(ids, id)
			if i <= at {
				t.Fatalf("loss %v: book %d shows after book %d", loss, i, at)
			}
			at = i
		}
	}
}

func TestTheSameBookSendsNothing(t *testing.T) {
	r := newRig(t, 1, playertest.Faults{})
	id, blocks := testBook(1, 2)
	r.tally.Show(id, blocks)
	r.until("the book shows", r.shows(id))
	r.net.ToPlayer()
	r.tally.Show(id, blocks)
	if n := r.net.ToPlayer(); n != 0 {
		t.Errorf("%d bytes for the same book", n)
	}
}

func TestEventsOnceAndInOrder(t *testing.T) {
	const count = 400 // more than one round of the Seq
	for _, loss := range []float64{0, 0.15, 0.5} {
		r := newRig(t, 3, faults(loss))
		r.until("connected", func() bool { return len(r.outs) > 0 })
		for i := range uint16(count) {
			r.player.Key(wire.KeyPress, i)
			r.clk.Advance(200 * time.Millisecond) // a fast finger
		}
		r.until("no event waits", func() bool { return r.player.Waiting() == 0 })
		var codes []uint16
		for _, o := range r.outs {
			switch o := o.(type) {
			case link.Event:
				codes = append(codes, o.Code)
			case link.Dropped:
				codes = append(codes, o.Code)
			}
		}
		if len(codes) != count {
			t.Fatalf("loss %v: %d events, want %d", loss, len(codes), count)
		}
		for i, c := range codes {
			if int(c) != i {
				t.Fatalf("loss %v: event %d is %d", loss, i, c)
			}
		}
		if n := len(outputs[link.Dropped](r)); loss < 0.5 && n > 0 {
			t.Errorf("loss %v: %d events dropped", loss, n)
		}
	}
}

// slow is a radio.
type slow struct{ link.Carrier }

func (slow) MaxAge() time.Duration { return link.RadioMaxAge }

func TestLateEventIsDropped(t *testing.T) {
	for _, c := range []struct {
		radio   bool
		late    time.Duration
		dropped int
	}{{false, 400 * time.Millisecond, 0}, {false, 600 * time.Millisecond, 1}, {true, 1400 * time.Millisecond, 0}, {true, 1600 * time.Millisecond, 1}} {
		r := &rig{t: t, clk: clock.NewFake(time.Unix(0, 0)), stop: [2]func(){func() {}, func() {}}}
		r.net = playertest.NewNet(r.clk, 1, playertest.Faults{})
		var carrier link.Carrier = r.net.Tally()
		if c.radio {
			carrier = slow{carrier}
		}
		r.tally = link.New(carrier, r.clk, 1, func(o link.Output) { r.outs = append(r.outs, o) })
		r.stop[0] = run(r.tally.Run)
		r.startPlayer(1)
		r.until("connected", func() bool { return len(outputs[link.Connected](r)) > 0 })
		r.net.SetFaults(playertest.Faults{Loss: 1})
		r.player.Key(wire.KeyPress, 5)
		r.clk.Advance(c.late)
		r.net.SetFaults(playertest.Faults{})
		r.until("no event waits", func() bool { return r.player.Waiting() == 0 })
		r.player.Key(wire.KeyPress, 6)
		r.until("no event waits", func() bool { return r.player.Waiting() == 0 })
		if d, e := outputs[link.Dropped](r), outputs[link.Event](r); len(d) != c.dropped || len(d)+len(e) != 2 || e[len(e)-1].Code != 6 {
			t.Errorf("%+v: dropped %v, events %v", c, d, e)
		}
		r.stop[0]()
		r.stop[1]()
	}
}

func TestPointerTotals(t *testing.T) {
	for _, loss := range []float64{0, 0.15, 0.5} {
		r := newRig(t, 11, faults(loss))
		r.until("connected", func() bool { return len(r.outs) > 0 })
		// The totals start near the end of their numbers.
		r.player.Point(func(p *wire.Pointer) {
			p.Seq, p.X, p.Y, p.Wheel, p.Taps, p.Holds = 0xfff0, 0xff00, 10, 0xffff, 254, 255
		})
		r.clk.Advance(time.Second)
		if n := len(outputs[link.Pointer](r)); n != 0 {
			t.Fatalf("the base gives %d movements", n)
		}
		for range 200 {
			r.player.Point(func(p *wire.Pointer) { p.X += 7; p.Y -= 3 })
			r.clk.Advance(12 * time.Millisecond)
		}
		r.player.Point(func(p *wire.Pointer) { p.Wheel += 4; p.Taps += 3; p.Holds += 2; p.Buttons = 2 })
		r.clk.Advance(2 * time.Second)
		var sum link.Pointer
		for _, p := range outputs[link.Pointer](r) {
			sum.X += p.X
			sum.Y += p.Y
			sum.Wheel += p.Wheel
			sum.Taps += p.Taps
			sum.Holds += p.Holds
			sum.Buttons = p.Buttons
		}
		if want := (link.Pointer{X: 1400, Y: -600, Wheel: 4, Taps: 3, Holds: 2, Buttons: 2}); sum != want {
			t.Errorf("loss %v: %+v, want %+v", loss, sum, want)
		}
	}
}

// The newest state of a gamepad wins: an older one that comes later does
// nothing.
func TestTiltIsTheNewest(t *testing.T) {
	r := newRig(t, 11, faults(0.15))
	r.until("connected", func() bool { return len(r.outs) > 0 })
	const n = 300
	for i := range n {
		r.player.Tilt(wire.Tilt{Up: int16(i + 1)})
		r.clk.Advance(5 * time.Millisecond)
	}
	r.clk.Advance(time.Second)
	got := outputs[link.Tilt](r)
	if len(got) < n/2 || len(got) == n {
		t.Errorf("%d of %d states", len(got), n)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Up <= got[i-1].Up {
			t.Fatalf("%d comes after %d", got[i].Up, got[i-1].Up)
		}
	}
}

// The player starts again: it gets the book again, and its events start
// from their new numbers.
func TestPlayerStartsAgain(t *testing.T) {
	for _, loss := range []float64{0, 0.15, 0.5} {
		r := newRig(t, 5, faults(loss))
		id, blocks := testBook(1, 4)
		r.tally.Show(id, blocks)
		for session := byte(2); session < 6; session++ {
			r.until("the book shows", r.shows(id))
			for range 3 {
				r.player.Key(wire.KeyPress, uint16(session))
			}
			r.until("no event waits", func() bool { return r.player.Waiting() == 0 })
			r.startPlayer(session)
		}
		r.until("the book shows", r.shows(id))
		if n := len(outputs[link.Event](r)) + len(outputs[link.Dropped](r)); n != 12 {
			t.Errorf("loss %v: %d events, want 12", loss, n)
		}
		if n := len(outputs[link.Connected](r)); n != 5 {
			t.Errorf("loss %v: connected %d times, want 5", loss, n)
		}
	}
}

// tally starts again: the player keeps its book until the new one is
// complete, and no event stays behind.
func TestTallyStartsAgain(t *testing.T) {
	for _, loss := range []float64{0, 0.15, 0.5} {
		r := newRig(t, 6, faults(loss))
		for i := range uint32(5) {
			r.outs = nil
			id, blocks := testBook(i, 4)
			r.tally.Show(id, blocks)
			r.player.Key(wire.KeyPress, uint16(i))
			r.until("the book shows", r.shows(id))
			r.until("no event waits", func() bool { return r.player.Waiting() == 0 })
			r.player.Key(wire.KeyPress, 99) // on its way in the restart
			r.clk.Advance(time.Duration(i) * 7 * time.Millisecond)
			r.startTally(byte(i) + 2)
			if pages, _ := r.player.Shown(); len(pages) != 2 {
				t.Fatalf("loss %v: the player lost its book", loss)
			}
		}
	}
}

func TestLost(t *testing.T) {
	r := newRig(t, 1, playertest.Faults{})
	r.until("connected", func() bool { return len(r.outs) == 1 })
	r.clk.Advance(10 * time.Second)
	if len(r.outs) != 1 {
		t.Fatalf("outputs %v while the player speaks", r.outs)
	}
	r.net.SetFaults(playertest.Faults{Loss: 1})
	r.clk.Advance(time.Second)
	r.net.ToPlayer()
	r.clk.Advance(time.Minute)
	if n := len(outputs[link.Lost](r)); n != 1 {
		t.Errorf("lost %d times, want 1", n)
	}
	r.net.SetFaults(playertest.Faults{})
	r.until("connected again", func() bool { return len(outputs[link.Connected](r)) == 2 })
}

// A tap that got lost before the player went silent does not click when it
// speaks again.
func TestNoClickAfterASilence(t *testing.T) {
	r := newRig(t, 1, playertest.Faults{})
	r.until("connected", func() bool { return len(r.outs) == 1 })
	r.player.Point(func(p *wire.Pointer) { p.X = 5 }) // the base
	r.clk.Advance(time.Second)
	r.net.SetFaults(playertest.Faults{Loss: 1})
	r.player.Point(func(p *wire.Pointer) { p.Taps++ })
	r.clk.Advance(time.Minute)
	r.net.SetFaults(playertest.Faults{})
	r.until("connected again", func() bool { return len(outputs[link.Connected](r)) == 2 })
	r.player.Point(func(p *wire.Pointer) { p.X++ })
	r.clk.Advance(time.Second)
	r.player.Point(func(p *wire.Pointer) { p.X += 2 })
	r.clk.Advance(time.Second)
	if got := outputs[link.Pointer](r); len(got) != 1 || got[0].Taps != 0 || got[0].X != 2 {
		t.Errorf("movements %+v, want only the last one", got)
	}
}

// fakeCarrier keeps the frames that tally sends.
type fakeCarrier struct {
	in   chan []byte
	sent []wire.Message
}

func (c *fakeCarrier) Send(f []byte) error {
	_, m, err := wire.Decode(f)
	c.sent = append(c.sent, m)
	return err
}
func (c *fakeCarrier) Receive() <-chan []byte { return c.in }
func (c *fakeCarrier) Close() error           { return nil }

// The cases that a good player does not make.
func TestMessages(t *testing.T) {
	hello := wire.Hello{Version: wire.Version, First: 255}
	long := make([]byte, 500)
	key := func(seq, age byte) wire.Event { return wire.Event{Seq: seq, Age: age, Kind: wire.KeyPress} }
	type msg struct {
		session byte
		m       wire.Message
	}
	for _, c := range []struct {
		name string
		in   []msg
		want []wire.Message // after the answers to the hellos
		outs int            // after Connected
	}{
		{"an unknown block", []msg{{1, wire.Want{Ref: 7, ID: 5, First: 2, Count: 3}}}, []wire.Message{wire.Part{Ref: 7, Index: 2, Bytes: []byte{}}}, 0},
		{"the end of a block", []msg{{1, wire.Want{Ref: 7, ID: wire.IDOf(long), First: 41, Count: 9}}},
			[]wire.Message{wire.Part{Ref: 7, Index: 41, Last: 41, Bytes: long[492:]}}, 0},
		{"after the end of a block", []msg{{1, wire.Want{ID: wire.IDOf(long), First: 42, Count: 9}}}, nil, 0},
		{"the Seq goes round", []msg{{1, key(255, 0)}, {1, key(1, 0)}}, []wire.Message{wire.Ack{Next: 1}, wire.Ack{Next: 2}}, 2},
		{"a repeat", []msg{{1, key(255, 0)}, {1, key(255, 0)}}, []wire.Message{wire.Ack{Next: 1}, wire.Ack{Next: 1}}, 1},
		{"a gap", []msg{{1, key(1, 0)}}, []wire.Message{wire.Ack{Next: 255}}, 0},
		{"the Seq 0", []msg{{1, key(0, 0)}}, []wire.Message{wire.Ack{Next: 255}}, 0},
		{"500 ms is not late", []msg{{1, key(255, 50)}}, []wire.Message{wire.Ack{Next: 1}}, 1},
		{"an unknown session", []msg{{9, key(255, 0)}}, nil, 0},
		{"a message to a player", []msg{{1, wire.Ack{Next: 3}}}, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			fc := &fakeCarrier{in: make(chan []byte, 10)}
			var outs []link.Output
			s := link.New(fc, clock.NewFake(time.Unix(0, 0)), 1, func(o link.Output) { outs = append(outs, o) })
			s.Show(wire.IDOf(long), link.Blocks{wire.IDOf(long): long})
			fc.in <- wire.Encode(1, hello)
			for _, m := range c.in {
				fc.in <- wire.Encode(m.session, m.m)
			}
			close(fc.in)
			s.Run(context.Background())
			if got, want := fmt.Sprint(fc.sent[1:]), fmt.Sprint(c.want); got != want {
				t.Errorf("sent %s, want %s", got, want)
			}
			if len(outs) != 1+c.outs {
				t.Errorf("outputs %v, want %d", outs, 1+c.outs)
			}
		})
	}
}

func TestWindow(t *testing.T) {
	fc := &fakeCarrier{in: make(chan []byte, 2)}
	s := link.New(fc, clock.NewFake(time.Unix(0, 0)), 1, func(link.Output) {})
	b := make([]byte, 4000)
	s.Show(wire.IDOf(b), link.Blocks{wire.IDOf(b): b})
	fc.in <- wire.Encode(1, wire.Hello{Version: wire.Version, First: 1})
	fc.in <- wire.Encode(1, wire.Want{ID: wire.IDOf(b), Count: 255})
	close(fc.in)
	s.Run(context.Background())
	if n := len(fc.sent) - 1; n != wire.Window {
		t.Errorf("%d parts, want %d", n, wire.Window)
	}
}

func TestSessions(t *testing.T) {
	fc := &fakeCarrier{in: make(chan []byte, 10)}
	var outs []link.Output
	s := link.New(fc, clock.NewFake(time.Unix(0, 0)), 1, func(o link.Output) { outs = append(outs, o) })
	h := wire.Hello{Version: wire.Version, First: 1}
	old := h
	old.Version = 99
	fc.in <- wire.Encode(3, old)
	fc.in <- wire.Encode(3, old)
	fc.in <- wire.Encode(1, h)
	fc.in <- wire.Encode(2, h)
	fc.in <- wire.Encode(1, h) // late
	fc.in <- wire.Encode(1, wire.Event{Seq: 1, Kind: wire.KeyPress})
	fc.in <- wire.Encode(2, wire.Event{Seq: 1, Kind: wire.KeyPress})
	close(fc.in)
	s.Run(context.Background())
	want := []link.Output{link.WrongVersion{Version: 99}, link.Connected{Hello: h}, link.Connected{Hello: h},
		link.Event{Event: wire.Event{Seq: 1, Kind: wire.KeyPress}}}
	if !slices.Equal(outs, want) {
		t.Errorf("outputs %+v, want %+v", outs, want)
	}
}
