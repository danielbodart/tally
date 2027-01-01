// Package link keeps one session with a player (package wire). It makes
// the player show the newest book, and it gives the events of the player:
// each key and touch once and in order, and the movement on a trackpad.
// It has no I/O: a Carrier takes the frames, and a clock gives the time.
//
// Frames can get lost, come twice or come late. Nothing here waits for an
// answer: tally tells the newest book again and again, and the player asks
// again for what it does not have.
package link

import (
	"context"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/wire"
)

const (
	// Every is the time between two Roots while the player is connected.
	Every = time.Second
	// Silence is how long a connected player says nothing before it is lost.
	Silence = 3 * time.Second
	// MaxAge is the greatest age of an event that still acts, on the cable.
	MaxAge = 500 * time.Millisecond
	// RadioMaxAge is that age on a radio. After a wake, the two radios need
	// up to a second to find each other, and the remote keeps the key for
	// that time (radio_wait_us in remote/src/link.zig).
	RadioMaxAge = 1500 * time.Millisecond
	// feedbackTimes is how many times a Feedback goes, feedbackEvery apart.
	feedbackTimes = 4
	feedbackEvery = 30 * time.Millisecond
	// ageUnit is the unit of wire.Event.Age.
	ageUnit = 10 * time.Millisecond
)

// MaxFrame is the most bytes in a frame of a carrier: the data of one
// frame of the radio. The cable keeps the same limit.
const MaxFrame = 25

// Carrier takes frames to and from the player. It can lose them.
type Carrier interface {
	// Send sends a frame. It does not wait for the player.
	Send(frame []byte) error
	// Receive gives the frames of the player. It closes at the end.
	Receive() <-chan []byte
	Close() error
}

// Slow is a Carrier that has another limit than MaxAge.
type Slow interface{ MaxAge() time.Duration }

// MaxAgeOf gives the greatest age of an event of a carrier.
func MaxAgeOf(c any) time.Duration {
	if s, ok := c.(Slow); ok {
		return s.MaxAge()
	}
	return MaxAge
}

// Output is what the session tells: a Connected, Battery, Lost,
// WrongVersion, Event, Dropped, Pointer or Tilt.
type Output interface{ output() }

// Connected tells that a player is there: a new one, one that started
// again, or one that was lost. Its keys and buttons are up at this time.
type Connected struct{ wire.Hello }

// Battery tells that the battery of a connected player changed.
type Battery struct {
	Percent byte // 255 if it is not known
	OnPower bool
}

// Lost tells that the player says nothing any more. A player that sleeps
// is also silent, so this is no error. All keys and buttons are up then.
type Lost struct{}

// WrongVersion tells that the program on the player has another version
// of the format. The session does not use that player.
type WrongVersion struct{ Version byte }

// Event is a key or a touch.
type Event struct{ wire.Event }

// Dropped is an event that came too late to act.
type Dropped struct{ wire.Event }

// Pointer is what changed on a trackpad since the last one.
type Pointer struct {
	X, Y, Wheel, Pan int
	Taps, Holds      int
	Buttons          byte // the buttons that are down now, as in wire.Pointer
}

// Tilt is the newest state of a gamepad.
type Tilt struct{ wire.Tilt }

func (Connected) output()    {}
func (Battery) output()      {}
func (Lost) output()         {}
func (WrongVersion) output() {}
func (Event) output()        {}
func (Dropped) output()      {}
func (Pointer) output()      {}
func (Tilt) output()         {}

// Blocks are the blocks of a book by their ids.
type Blocks map[wire.ID][]byte

type book struct {
	gen    byte // 0 is no book
	id     wire.ID
	blocks Blocks
}

// Session is one session of tally with a player.
type Session struct {
	carrier Carrier
	clk     clock.Clock
	id      byte
	out     func(Output)

	mu            sync.Mutex
	newest, shown book // shown has no blocks if tally does not know it
	player        player
	retired       map[byte]time.Time // the old sessions of the player, and their ends
	badVersion    byte
	beat, silence clock.Timer   // nil while no player is connected
	feedback      wire.Feedback // the last one
	feedbackTimer clock.Timer   // nil while it does not go again
	sticks        wire.Sticks   // the last ones, and when they went
	sticksAt      time.Time
	closed        bool
	queue         []Output

	outMu sync.Mutex // keeps the order of the outputs
}

// player is the session of the player.
type player struct {
	known     bool
	connected bool
	session   byte
	heard     time.Time
	hello     wire.Hello
	next      byte // the Seq of the event that tally expects
	pointer   *wire.Pointer
	tilt      *wire.Tilt
	// What is down, as the outputs told it, and when the last state came.
	buttons           byte
	tilted            bool
	pointedAt, tiltAt time.Time
	// sent is the time on the player in the last frame, in ms, and early is
	// the time here minus sent for the frame that was the least time on its
	// way.
	sent, early int64
	clocked     bool
}

// late gives how much longer than the fastest one a frame was on its way.
// The clock of tally tells it, because somebody can hold a frame back. The
// frame has only the low bits of the time.
func (p *player) late(now time.Time, millis uint16) time.Duration {
	p.sent += int64(int16(millis - uint16(p.sent)))
	d := now.UnixMilli() - p.sent
	if !p.clocked || d < p.early {
		p.early, p.clocked = d, true
	}
	return time.Duration(d-p.early) * time.Millisecond
}

// New makes a session. Give each one another id than the last one, so that
// the player can tell them apart. out gets the outputs one at a time. It
// must be fast, and it may call Show.
func New(c Carrier, clk clock.Clock, id byte, out func(Output)) *Session {
	return &Session{carrier: c, clk: clk, id: id, out: out, retired: map[byte]time.Time{},
		feedback: wire.Feedback{Seq: 1, Buzz: wire.BuzzStop}}
}

// Run reads the frames until ctx or the carrier ends. It closes the carrier.
func (s *Session) Run(ctx context.Context) {
	defer s.close()
	frames := s.carrier.Receive()
	for {
		select {
		case <-ctx.Done():
			return
		case f, ok := <-frames:
			if !ok {
				return
			}
			s.receive(f)
		}
	}
}

func (s *Session) close() {
	s.mu.Lock()
	s.closed = true
	s.stopTimers()
	s.mu.Unlock()
	_ = s.carrier.Close()
}

// Show makes a book the newest one. blocks has every block of it, and does
// not change after this.
func (s *Session) Show(id wire.ID, blocks Blocks) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.newest.gen != 0 && s.newest.id == id {
		return
	}
	s.newest = book{gen: After(s.newest.gen), id: id, blocks: blocks}
	if s.player.connected {
		s.sendRoot()
	}
}

// sticksEvery is how often Sticks that did not change go again, as an answer
// to a Tilt: the last ones can be lost.
const sticksEvery = 500 * time.Millisecond

// Sticks tells a connected player what its gamepad shows. Call it for each
// Tilt.
func (s *Session) Sticks(m wire.Sticks) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	if s.closed || !s.player.connected || m == s.sticks && now.Sub(s.sticksAt) < sticksEvery {
		return
	}
	s.sticks, s.sticksAt = m, now
	s.send(m)
}

// Buzz makes a connected player buzz.
func (s *Session) Buzz(b wire.Buzz) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.player.connected {
		return
	}
	s.feedback = wire.Feedback{Seq: After(s.feedback.Seq), Buzz: b}
	s.send(s.feedback)
	s.feedbackAgain(feedbackTimes - 1)
}

// feedbackAgain sends the last Feedback again n times, the first one after
// feedbackEvery. Call it with mu held.
func (s *Session) feedbackAgain(n int) {
	if s.feedbackTimer != nil {
		s.feedbackTimer.Stop()
		s.feedbackTimer = nil
	}
	if n == 0 {
		return
	}
	var t clock.Timer
	t = s.clk.AfterFunc(feedbackEvery, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.feedbackTimer == t {
			s.send(s.feedback)
			s.feedbackAgain(n - 1)
		}
	})
	s.feedbackTimer = t
}

// After gives the number after n: 1 to 255, then 1 again.
func After(n byte) byte { return n%255 + 1 }

// ahead tells if the number b comes after a, at most half a round away.
func ahead(a, b byte) bool {
	d := (int(b) - int(a) + 255) % 255
	return d > 0 && d < 128
}

func (s *Session) receive(frame []byte) {
	session, m, err := wire.Decode(frame)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.take(session, m)
	s.mu.Unlock()
	s.deliver()
}

// deliver gives the outputs that wait. It holds no lock that Show needs.
func (s *Session) deliver() {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	s.mu.Lock()
	q := s.queue
	s.queue = nil
	s.mu.Unlock()
	for _, o := range q {
		s.out(o)
	}
}

// take does a message of the player. Call it with mu held.
func (s *Session) take(session byte, m wire.Message) {
	if s.closed {
		return
	}
	p := &s.player
	hello, isHello := m.(wire.Hello)
	if isHello && !s.meet(session, hello) {
		return
	}
	if !p.known || session != p.session {
		return
	}
	switch m.(type) {
	case wire.Hello, wire.Want, wire.Event, wire.Pointer, wire.Tilt:
	default:
		return // a message to a player
	}
	p.heard = s.clk.Now()
	if !p.connected {
		p.connected = true
		s.queue = append(s.queue, Connected{p.hello})
		s.beat = s.clk.AfterFunc(Every, s.onBeat)
		s.silence = s.clk.AfterFunc(Silence, s.onSilence)
		// The player only learns the Seq of the first Feedback of a session
		// of tally, so the last one goes before a new one can.
		s.feedbackAgain(feedbackTimes)
	}
	switch m := m.(type) {
	case wire.Hello:
		s.sendRoot()
	case wire.Want:
		s.answer(m)
	case wire.Event:
		s.event(m)
	case wire.Pointer:
		s.pointer(m)
	case wire.Tilt:
		s.tilt(m)
	}
}

// meet does the part of a Hello that names the session of the player. It
// is false for a Hello of an old session or of another version.
func (s *Session) meet(session byte, h wire.Hello) bool {
	if h.Version != wire.Version {
		if s.badVersion != h.Version {
			s.badVersion = h.Version
			s.queue = append(s.queue, WrongVersion{h.Version})
		}
		return false
	}
	p := &s.player
	now := s.clk.Now()
	if !p.known || p.session != session {
		if end, ok := s.retired[session]; ok && now.Sub(end) < Silence {
			return false // it was late on its way
		}
		if p.known {
			s.retired[p.session] = now
		}
		s.stopTimers()
		s.letGo(true, true)
		*p = player{known: true, session: session, next: h.First}
		s.badVersion = 0
	} else if ahead(p.next, h.First) {
		// The last session of tally acknowledged these events.
		p.next = h.First
	}
	if p.connected && (h.Battery != p.hello.Battery || h.OnPower != p.hello.OnPower) {
		s.queue = append(s.queue, Battery{h.Battery, h.OnPower})
	}
	p.early++ // the two clocks do not run at the same speed
	p.late(now, h.Millis)
	p.hello = h
	if s.shown.gen != h.Shown {
		s.shown = book{}
		if s.newest.gen == h.Shown {
			s.shown = s.newest
		}
	}
	return true
}

func (s *Session) stopTimers() {
	if s.feedbackTimer != nil {
		s.feedbackTimer.Stop()
		s.feedbackTimer = nil
	}
	if s.beat != nil {
		s.beat.Stop()
		s.silence.Stop()
		s.beat, s.silence = nil, nil
	}
}

func (s *Session) onBeat() {
	s.mu.Lock()
	if s.beat != nil {
		s.sendRoot()
		s.send(s.feedback)
		s.beat = s.clk.AfterFunc(Every, s.onBeat)
		now := s.clk.Now()
		s.letGo(now.Sub(s.player.pointedAt) >= Silence, now.Sub(s.player.tiltAt) >= Silence)
	}
	s.mu.Unlock()
	s.deliver()
}

// letGo releases what is down on a trackpad or a gamepad. The player sends
// its state each second while the page shows, so a silent one is no reason
// to keep a button down. Call it with mu held.
func (s *Session) letGo(pointer, tilt bool) {
	p := &s.player
	if pointer && p.buttons != 0 {
		p.buttons = 0
		s.queue = append(s.queue, Pointer{})
	}
	if tilt && p.tilted {
		p.tilted = false
		s.queue = append(s.queue, Tilt{})
	}
}

func (s *Session) onSilence() {
	s.mu.Lock()
	if s.silence != nil {
		if left := Silence - s.clk.Now().Sub(s.player.heard); left > 0 {
			s.silence = s.clk.AfterFunc(left, s.onSilence)
		} else {
			s.stopTimers()
			s.player.connected, s.player.clocked = false, false
			// A click of before the silence must not come after it.
			s.letGo(true, true)
			s.player.pointer, s.player.tilt = nil, nil
			s.queue = append(s.queue, Lost{})
		}
	}
	s.mu.Unlock()
	s.deliver()
}

// send sends a message. A frame that does not go is as good as a lost one.
func (s *Session) send(m wire.Message) { _ = s.carrier.Send(wire.Encode(s.id, m)) }

func (s *Session) sendRoot() {
	if s.newest.gen != 0 {
		s.send(wire.Root{Gen: s.newest.gen, Book: s.newest.id, Next: s.player.next})
	}
}

func (s *Session) answer(w wire.Want) {
	b, ok := s.newest.blocks[w.ID]
	if !ok {
		b, ok = s.shown.blocks[w.ID]
	}
	if !ok {
		s.send(wire.Part{Ref: w.Ref, Index: w.First})
		return
	}
	last := (len(b) - 1) / wire.PartSize
	for i := int(w.First); i <= min(last, int(w.First)+min(int(w.Count), wire.Window)-1); i++ {
		at := i * wire.PartSize
		s.send(wire.Part{Ref: w.Ref, Index: byte(i), Last: byte(last), Bytes: b[at:min(at+wire.PartSize, len(b))]})
	}
}

func (s *Session) event(e wire.Event) {
	if e.Seq != 0 && e.Seq == s.player.next {
		s.player.next = After(e.Seq)
		if time.Duration(e.Age)*ageUnit+s.player.late(s.clk.Now(), e.Millis) > MaxAgeOf(s.carrier) {
			s.queue = append(s.queue, Dropped{e})
		} else {
			s.queue = append(s.queue, Event{e})
		}
	}
	s.send(wire.Ack{Next: s.player.next})
}

func (s *Session) pointer(m wire.Pointer) {
	old := s.player.pointer
	if old != nil && int16(m.Seq-old.Seq) <= 0 {
		return
	}
	s.player.pointer = &m
	// The first one, or one that is late, is only where the totals start.
	if late := s.late(m.Millis); old == nil || late {
		return
	}
	s.player.pointedAt = s.clk.Now()
	d := Pointer{
		X: int(int16(m.X - old.X)), Y: int(int16(m.Y - old.Y)), Wheel: int(int8(m.Wheel - old.Wheel)), Pan: int(int8(m.Pan - old.Pan)),
		Taps: int(m.Taps - old.Taps), Holds: int(m.Holds - old.Holds),
		Buttons: m.Buttons,
	}
	if (d != Pointer{Buttons: s.player.buttons}) {
		s.player.buttons = d.Buttons
		s.queue = append(s.queue, d)
	}
}

func (s *Session) tilt(m wire.Tilt) {
	old := s.player.tilt
	// After a silence, the short Seq tells nothing.
	if old != nil && int8(m.Seq-old.Seq) <= 0 && s.clk.Now().Sub(s.player.tiltAt) < time.Second {
		return
	}
	s.player.tilt = &m
	if s.late(m.Millis) {
		return
	}
	s.player.tiltAt = s.clk.Now()
	s.player.tilted = m != wire.Tilt{Seq: m.Seq, Millis: m.Millis}
	s.queue = append(s.queue, Tilt{m})
}

// late tells that a state of a trackpad or a gamepad is too old to act.
func (s *Session) late(millis uint16) bool {
	return s.player.late(s.clk.Now(), millis) > MaxAgeOf(s.carrier)
}
