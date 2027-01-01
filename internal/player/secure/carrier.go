package secure

import (
	"bytes"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/internal/player/wire/frozen"
)

// Frame is a frame of a player, with the way that it came.
type Frame struct {
	Bytes []byte
	// Cable is the address of the player on the cable, or "" for a radio.
	// Only a player on the cable can get a key.
	Cable string
	// Reply sends a frame back on the same way.
	Reply func([]byte) error
}

// Below is what a Carrier needs: the cable, a radio, or both joined. One
// Carrier on top has the key for all of them.
type Below interface {
	// Send sends a frame on the best way to the player.
	Send(frame []byte) error
	// Receive gives the frames of the player. It closes at the end.
	Receive() <-chan Frame
	Close() error
}

const (
	// silence ends a session, so that a frame that somebody holds back does
	// nothing later. The player starts a new one after a shorter time.
	silence = link.Silence
	// nextFor is how long the player has to use a new session. The first
	// frame tells link the clock of the player, so a frame that somebody
	// holds back from the start makes the others look younger by this time.
	// radio_event_us in remote/src/link.zig counts on it.
	nextFor = time.Second
	// offerFor is how long a new key waits for its player, and offerEvery
	// the time between two new keys: a player writes each one to its flash.
	offerFor   = 10 * time.Second
	offerEvery = time.Minute
)

// ErrNoSession tells that no player has a session.
var ErrNoSession = errors.New("secure: no session")

// Carrier is the side of tally: a link.Carrier on top of the real ones. The
// player starts each handshake, when it has no session or gets no answer.
type Carrier struct {
	under Below
	store Store
	clk   clock.Clock
	log   func(string)

	frames <-chan []byte
	stop   func()

	mu    sync.Mutex
	key   *Key   // nil if no player is paired
	offer *offer // the last new key
	air   whole  // the pieces of an Open over a radio
	cable whole  // and over the cable, from the player at peer
	peer  string
	live  *session
	// waits has the sessions of the last Opens, the oldest first. One takes
	// the place of live with the first frame that the player seals in it,
	// and the others end. An Open can be an old one that somebody repeats,
	// so it must not push the real one away.
	waits []*session
	// used has the start of each Open whose session came into use, the
	// oldest first. Such an Open starts nothing again: somebody who repeats
	// it could push the session of a new one away.
	used []mark
	end  clock.Timer
	told map[string]bool
}

type session struct {
	send    Sender
	receive Receiver
	heard   time.Time // the last frame, or the start
	// other is true if the player has another wire.Version. Then only the
	// messages of package frozen go, in both directions.
	other bool
	// While it waits: its Open, and the Accept for it.
	open   []byte
	answer [][]byte
}

// maxWaits is how many sessions wait for their first frame.
const maxWaits = 8

// mark is enough of an Open to know it again: most of its public key.
type mark [16]byte

// maxUsed is about a month of use.
const maxUsed = 1000

// offer is a key that went to a player on the cable. It takes the place of
// the key when the player uses it.
type offer struct {
	key  Key
	peer string // "" when it is used
	at   time.Time
}

// New makes the carrier. The key never goes to log.
func New(under Below, store Store, clk clock.Clock, log func(string)) *Carrier {
	c := &Carrier{under: under, store: store, clk: clk, log: log, air: whole{cut: openCut}, cable: whole{cut: openCut}, told: map[string]bool{}}
	key, err := store.Load()
	if err != nil {
		log("cannot read the key of the remote: " + err.Error())
	}
	c.key = key
	c.frames, c.stop = Pipe(under.Receive(), func(f Frame) ([]byte, bool) {
		b := c.receive(f)
		return b, b != nil
	})
	return c
}

// Send seals a frame for the player.
func (c *Carrier) Send(frame []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.lives(c.live) || c.live.other && !frozen.Is(frame) {
		return ErrNoSession
	}
	return c.under.Send(c.live.send.Seal(frame))
}

// Receive gives the frames of the player.
func (c *Carrier) Receive() <-chan []byte { return c.frames }

// MaxAge gives the greatest age of an event, which the carrier below knows.
func (c *Carrier) MaxAge() time.Duration { return link.MaxAgeOf(c.under) }

// Close ends the carrier, and the one below.
func (c *Carrier) Close() error {
	c.stop()
	c.mu.Lock()
	c.forget(true)
	c.mu.Unlock()
	return c.under.Close()
}

func (c *Carrier) lives(s *session) bool {
	if s == nil {
		return false
	}
	limit := silence
	if s != c.live {
		limit = nextFor
	}
	return c.clk.Now().Sub(s.heard) < limit
}

// forget erases the keys of each session at its end, so that the memory does
// not open a recording later. The libraries can leave copies, until the
// runtime uses their memory again. It calls itself again while a session
// lives.
func (c *Carrier) forget(all bool) {
	if c.live != nil && (all || !c.lives(c.live)) {
		*c.live = session{}
		c.live = nil
	}
	c.waits = slices.DeleteFunc(c.waits, func(s *session) bool {
		gone := all || !c.lives(s)
		if gone {
			*s = session{}
		}
		return gone
	})
	if c.end != nil {
		c.end.Stop()
		c.end = nil
	}
	if c.live != nil || len(c.waits) > 0 {
		c.end = c.clk.AfterFunc(silence, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.forget(false)
		})
	}
}

// receive gives the frame in a sealed one, or nil.
func (c *Carrier) receive(f Frame) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range append([]*session{c.live}, c.waits...) {
		if !c.lives(s) {
			continue
		}
		if b, ok := s.receive.Open(f.Bytes); ok {
			s.heard = c.clk.Now()
			if s != c.live {
				c.use(s)
			}
			if s.other && !frozen.Is(b) {
				return nil
			}
			return b
		}
	}
	if f.Cable != "" && f.Cable != c.peer {
		c.peer, c.cable = f.Cable, whole{cut: openCut}
	}
	pieces := &c.air
	if f.Cable != "" {
		pieces = &c.cable
	}
	if m := pieces.add(f.Bytes); m != nil {
		c.open(f, m)
	} else if len(f.Bytes) == 12 && wire.Type(f.Bytes[0]) == wire.TypeHello {
		c.tell("the program on the remote does not encrypt: install the program of this tally")
	}
	return nil
}

// use makes a session that waits the live one, and ends the others.
func (c *Carrier) use(s *session) {
	if c.used = append(c.used, mark(s.open)); len(c.used) > maxUsed {
		c.used = c.used[1:]
	}
	s.open, s.answer = nil, nil
	c.waits = slices.DeleteFunc(c.waits, func(w *session) bool { return w == s })
	c.forget(true)
	c.live = s
	c.forget(false)
}

// tell logs a line once.
func (c *Carrier) tell(s string) {
	if !c.told[s] {
		c.told[s] = true
		c.log(s)
	}
}

// open takes a whole Open.
func (c *Carrier) open(f Frame, m []byte) {
	switch {
	case c.key != nil && c.accept(f, *c.key, m):
	case f.Cable == "":
		c.tell("a remote has another key: connect it with the cable once")
	default:
		c.pair(f, m)
	}
}

// pair gives a player on the cable a new key, or takes the one that it got.
func (c *Carrier) pair(f Frame, m []byte) {
	now := c.clk.Now()
	if c.offer == nil || now.Sub(c.offer.at) >= offerEvery {
		c.offer = &offer{peer: f.Cable, at: now}
		_, _ = rand.Read(c.offer.key[:]) // it never fails
	}
	o := c.offer
	if o.peer != f.Cable || now.Sub(o.at) >= offerFor {
		return
	}
	if _, _, _, _, ok := accept(o.key, m, nil); !ok {
		reply(f, pairCut.frames(o.key[:]))
		return
	}
	if c.store.Save(o.key) != nil {
		c.tell("cannot write the file with the key of the remote: look at the state directory")
		return
	}
	c.key, o.peer = &o.key, ""
	c.log("paired with the remote over the cable: it has a new key")
	c.accept(f, *c.key, m)
}

// accept answers an Open of this key, and is false for another one. The same
// Open again gets the same answer for some time, because a frame can get
// lost.
func (c *Carrier) accept(f Frame, key Key, m []byte) bool {
	for _, s := range c.waits {
		if c.lives(s) && bytes.Equal(m, s.open) {
			reply(f, s.answer)
			return true
		}
	}
	version, answer, down, up, ok := accept(key, m, nil)
	if !ok {
		return false
	}
	if slices.Contains(c.used, mark(m)) {
		return true
	}
	other := version != wire.Version
	if other {
		c.tell("the program on the remote uses another version of the messages: it can only get an update")
	}
	if len(c.waits) == maxWaits {
		*c.waits[0] = session{}
		c.waits = c.waits[1:]
	}
	c.waits = append(c.waits, &session{send: down, receive: up, heard: c.clk.Now(), other: other, open: m, answer: answer})
	c.forget(false)
	reply(f, answer)
	return true
}

func reply(f Frame, frames [][]byte) {
	for _, b := range frames {
		_ = f.Reply(b)
	}
}

// Pipe gives what f makes of each value of in, unless f gives false. A zero
// value comes after each one: the receiver takes it only when it is done
// with the value, which the net of the tests waits for.
func Pipe[A, B any](in <-chan A, f func(A) (B, bool)) (out <-chan B, stop func()) {
	c, done := make(chan B), make(chan struct{})
	give := func(v B) bool {
		select {
		case c <- v:
			return true
		case <-done:
			return false
		}
	}
	go func() {
		defer close(c)
		for {
			select {
			case a, ok := <-in:
				if !ok {
					return
				}
				var zero B
				if b, ok := f(a); ok && !(give(b) && give(zero)) {
					return
				}
			case <-done:
				return
			}
		}
	}()
	return c, sync.OnceFunc(func() { close(done) })
}
