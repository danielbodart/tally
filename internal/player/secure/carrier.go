package secure

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sync"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
)

// ErrNoSession tells that no player made a session yet.
var ErrNoSession = errors.New("secure: no session yet")

// Carrier is the side of tally: a link.Carrier on top of another one. The
// player starts each handshake, when it has no session or gets no answer.
type Carrier struct {
	under link.Carrier
	store Store
	pairs bool
	log   func(string)

	frames <-chan []byte
	stop   func()

	mu     sync.Mutex
	key    *Key // nil if no player is paired
	newest uint64
	// offer is a key that went to a player over the cable, and that no
	// player used yet. It takes the place of key when a player does.
	offer *Key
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
}

// New makes the carrier. pairs tells that the carrier below is a cable: a
// player that has no key of this tally then gets one. Never set it for a
// radio. The key never goes to log.
func New(under link.Carrier, store Store, pairs bool, log func(string)) *Carrier {
	c := &Carrier{under: under, store: store, pairs: pairs, log: log, told: map[string]bool{}}
	key, err := store.Load()
	if err != nil {
		log("cannot read the key of the remote: " + err.Error())
	}
	c.key = key
	c.frames, c.stop = Pipe(under, c.receive)
	return c
}

// Send seals a frame for the player.
func (c *Carrier) Send(frame []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.live == nil {
		return ErrNoSession
	}
	return c.under.Send(c.live.send.Seal(frame))
}

// Receive gives the frames of the player.
func (c *Carrier) Receive() <-chan []byte { return c.frames }

// Close ends the carrier, and the one below.
func (c *Carrier) Close() error {
	c.stop()
	return c.under.Close()
}

// receive gives the frame in a sealed one, or nil.
func (c *Carrier) receive(b []byte) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(b) == 0 {
		return nil
	}
	if c.live != nil {
		if f, ok := c.live.receive.Open(b); ok {
			return f
		}
	}
	if c.next != nil {
		if f, ok := c.next.receive.Open(b); ok {
			c.live, c.next = c.next, nil
			return f
		}
	}
	switch _, _, open := read(kindOpen, openSize, b); {
	case open:
		c.open(b)
	case len(b) == 12 && wire.Type(b[0]) == wire.TypeHello:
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

func (c *Carrier) open(b []byte) {
	if c.key != nil {
		if theirs, ok := readOpen(*c.key, b); ok {
			c.answer(theirs)
			return
		}
	}
	if !c.pairs {
		c.tell("a remote has another key: connect it with the cable once")
		return
	}
	if c.offer != nil {
		if theirs, ok := readOpen(*c.offer, b); ok {
			// Only now is the key in use. Until then it can go out again:
			// see "Why no nonce comes twice" in docs/harmony-remote.md.
			if err := c.store.Save(*c.offer); err != nil {
				c.tell("cannot keep the key of the remote: " + err.Error())
				return
			}
			c.key, c.offer, c.newest, c.next = c.offer, nil, 0, nil
			c.log("paired with the remote over the cable: it has a new key")
			c.answer(theirs)
			return
		}
	} else {
		c.offer = new(Key(random()))
	}
	_ = c.under.Send(pair(*c.offer))
}

// answer accepts an Open of the key. An older one is late, or somebody
// repeats it. The same one again gets the same answer.
func (c *Carrier) answer(theirs [16]byte) {
	n := binary.LittleEndian.Uint64(theirs[:])
	if n < c.newest || n == c.newest && c.next == nil {
		return
	}
	if n > c.newest {
		ours := random()
		up, down := sessionKeys(*c.key, theirs, ours)
		c.newest = n
		c.next = &session{Sender{key: down}, Receiver{key: up}}
		c.accept = accept(*c.key, theirs, ours)
	}
	_ = c.under.Send(c.accept)
}

func random() (b [16]byte) {
	_, _ = rand.Read(b[:]) // it never fails
	return b
}

// Pipe gives each frame of a carrier to open, and what open gives to
// frames. An empty frame comes after each one: the receiver takes it only
// when it is done with the frame, which the net of the tests waits for.
func Pipe(under link.Carrier, open func([]byte) []byte) (frames <-chan []byte, stop func()) {
	out, done := make(chan []byte), make(chan struct{})
	give := func(f []byte) bool {
		select {
		case out <- f:
			return true
		case <-done:
			return false
		}
	}
	go func() {
		defer close(out)
		in := under.Receive()
		for {
			select {
			case b, ok := <-in:
				if !ok {
					return
				}
				if f := open(b); f != nil && !(give(f) && give(nil)) {
					return
				}
			case <-done:
				return
			}
		}
	}()
	return out, sync.OnceFunc(func() { close(done) })
}
