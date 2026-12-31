package secure

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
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

	mu     sync.Mutex
	key    *Key   // nil if no player is paired
	newest uint64 // the number of the newest Open
	offer  *offer // the last new key
	// next is the session of the newest Open. It takes the place of live
	// with the first frame that the player seals in it, because an Open can
	// be an old one that somebody repeats.
	live, next *session
	accept     []byte // the answer that made next
	told       map[string]bool
}

type session struct {
	send    Sender
	receive Receiver
	heard   time.Time // the last frame, or the start
	// other is true if the player has another wire.Version. Then only the
	// messages of package frozen go, in both directions.
	other bool
}

// offer is a key that went to a player on the cable. It takes the place of
// the key when the player uses it.
type offer struct {
	key  Key
	peer string // "" when it is used
	at   time.Time
}

// New makes the carrier. The key never goes to log.
func New(under Below, store Store, clk clock.Clock, log func(string)) *Carrier {
	c := &Carrier{under: under, store: store, clk: clk, log: log, told: map[string]bool{}}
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
	return c.under.Close()
}

func (c *Carrier) lives(s *session) bool {
	limit := silence
	if s == c.next {
		limit = nextFor
	}
	return s != nil && c.clk.Now().Sub(s.heard) < limit
}

// receive gives the frame in a sealed one, or nil.
func (c *Carrier) receive(f Frame) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range []*session{c.live, c.next} {
		if !c.lives(s) {
			continue
		}
		if b, ok := s.receive.Open(f.Bytes); ok {
			s.heard = c.clk.Now()
			if s == c.next {
				c.live, c.next = s, nil
			}
			if s.other && !frozen.Is(b) {
				return nil
			}
			return b
		}
	}
	switch theirs, _, open := read(kindOpen, openSize, f.Bytes); {
	case open:
		c.open(f, theirs)
	case len(f.Bytes) == 12 && wire.Type(f.Bytes[0]) == wire.TypeHello:
		c.tell("the program on the remote does not encrypt: install the program of this tally")
	}
	return nil
}

// tell logs a line once.
func (c *Carrier) tell(s string) {
	if !c.told[s] {
		c.told[s] = true
		c.log(s)
	}
}

func (c *Carrier) open(f Frame, theirs [16]byte) {
	ours := c.key != nil && opens(*c.key, f.Bytes)
	n := binary.LittleEndian.Uint64(theirs[:])
	const starts = 32 // the high bits of n
	switch old := ours && n>>starts < c.newest>>starts; {
	case !ours && f.Cable == "":
		c.tell("a remote has another key: connect it with the cable once")
	case ours && !old:
		c.answer(f, theirs, n)
	case f.Cable == "":
		c.tell("an old handshake came. If the remote has no connection, connect it with the cable once")
	default:
		c.pair(f, theirs, n)
	}
}

// pair gives a player on the cable a new key, or takes the one that it got.
func (c *Carrier) pair(f Frame, theirs [16]byte, n uint64) {
	now := c.clk.Now()
	if c.offer == nil || now.Sub(c.offer.at) >= offerEvery {
		c.offer = &offer{Key(random()), f.Cable, now}
	}
	o := c.offer
	if o.peer != f.Cable || now.Sub(o.at) >= offerFor {
		return
	}
	if !opens(o.key, f.Bytes) {
		_ = f.Reply(pair(o.key))
		return
	}
	// Only now is the key in use. Until then it can go out again: see "Why
	// no nonce comes twice" in docs/harmony-remote.md.
	if c.store.Save(o.key) != nil {
		c.tell("cannot write the file with the key of the remote: look at the state directory")
		return
	}
	c.key, c.newest, c.next, o.peer = &o.key, 0, nil, ""
	c.log("paired with the remote over the cable: it has a new key")
	c.answer(f, theirs, n)
}

// answer accepts an Open of the key. An older one is late, or somebody
// repeats it. The same one again gets the same answer for some time.
func (c *Carrier) answer(f Frame, theirs [16]byte, n uint64) {
	if n < c.newest {
		return
	}
	other := theirs[8] != wire.Version
	if other {
		c.tell("the program on the remote uses another version of the messages: it can only get an update")
	}
	if n > c.newest || !c.lives(c.next) {
		ours := random()
		up, down := sessionKeys(*c.key, theirs, ours)
		c.newest = n
		c.next = &session{Sender{key: down}, Receiver{key: up}, c.clk.Now(), other}
		c.accept = accept(*c.key, theirs, ours)
	}
	_ = f.Reply(c.accept)
}

func random() (b [16]byte) {
	_, _ = rand.Read(b[:]) // it never fails
	return b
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
