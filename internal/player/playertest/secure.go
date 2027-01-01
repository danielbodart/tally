package playertest

import (
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
)

// patience is how long the player waits for an answer in a session before it
// starts a handshake, and again the time until the Open goes once more.
const (
	patience  = 200 * time.Millisecond
	openAgain = 80 * time.Millisecond
)

// silence is how long a session lives without a frame. tally keeps it longer.
const silence = 2500 * time.Millisecond

// Flash is what a player keeps over a restart: its key.
type Flash struct {
	Key *secure.Key
	// Version is the wire.Version of the program, or 0 for the one of here.
	Version byte
}

// Secure is the side of the player of package secure, as remote/src/secure.zig
// is on the remote.
type Secure struct {
	under  link.Carrier
	clk    clock.Clock
	flash  *Flash
	pairs  bool
	frames <-chan []byte
	stop   func()

	mu      sync.Mutex
	opening *secure.Opening // the handshake on its way, or nil
	opened  time.Time       // when its Open went
	pairing *secure.Pairing
	send    *secure.Sender
	receive *secure.Receiver
	hello   []byte    // the last one, until an answer
	asked   time.Time // the first frame with no answer, or 0
	last    time.Time // the last frame that went
	heard   time.Time // the last frame that came, or the start of the session
	timer   clock.Timer
	closed  bool
}

// NewSecure makes the carrier of a player that starts.
func NewSecure(under link.Carrier, clk clock.Clock, flash *Flash, pairs bool) *Secure {
	s := &Secure{under: under, clk: clk, flash: flash, pairs: pairs, pairing: secure.NewPairing()}
	s.frames, s.stop = secure.Pipe(under.Receive(), func(b []byte) ([]byte, bool) {
		f := s.take(b)
		return f, f != nil
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.look()
	return s
}

// Send seals a frame for tally, and starts a handshake if there is no session.
func (s *Secure) Send(frame []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if wire.Type(frame[0]) == wire.TypeHello {
		s.hello = append([]byte(nil), frame...)
	}
	now := s.clk.Now()
	if now.Sub(s.last) >= silence || now.Sub(s.heard) >= silence {
		s.send, s.receive = nil, nil
	}
	s.last = now
	if s.asked.IsZero() && wire.Type(frame[0]) != wire.TypePointer && wire.Type(frame[0]) != wire.TypeTilt {
		s.asked = s.clk.Now()
		if s.send == nil {
			s.open()
		}
	}
	if s.send == nil {
		return secure.ErrNoSession
	}
	return s.under.Send(s.send.Seal(frame))
}

// open sends the Open, a new one only after the last one had its answer.
func (s *Secure) open() {
	if s.opening == nil {
		var key secure.Key // no key: tally does not know this one
		if s.flash.Key != nil {
			key = *s.flash.Key
		}
		version := byte(wire.Version)
		if s.flash.Version != 0 {
			version = s.flash.Version
		}
		s.opening = secure.OpenAs(key, version)
	}
	s.opened = s.clk.Now()
	for _, f := range s.opening.Frames {
		_ = s.under.Send(f)
	}
}

// look starts a handshake again and again while tally does not answer.
func (s *Secure) look() {
	if s.closed {
		return
	}
	now := s.clk.Now()
	if !s.asked.IsZero() && (s.send == nil || now.Sub(s.asked) >= patience) && now.Sub(s.opened) >= openAgain {
		s.open()
	}
	s.timer = s.clk.AfterFunc(openAgain/2, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.look()
	})
}

func (s *Secure) take(b []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.receive != nil {
		if f, ok := s.receive.Open(b); ok {
			s.asked, s.hello, s.heard = time.Time{}, nil, s.clk.Now()
			return f
		}
	}
	if s.asked.IsZero() {
		return nil // no handshake is on its way
	}
	if key, ok := s.pairing.Paired(b); ok && s.pairs && (s.flash.Key == nil || *s.flash.Key != key) {
		s.flash.Key, s.opening = &key, nil
		s.open()
		return nil
	}
	if s.opening == nil {
		return nil
	}
	if send, receive, ok := s.opening.Accepted(b); ok {
		s.send, s.receive, s.opening = send, receive, nil
		s.heard = s.clk.Now()
		s.asked, s.last = s.heard, s.heard
		if s.hello != nil {
			_ = s.under.Send(s.send.Seal(s.hello))
		}
	}
	return nil
}

// Receive gives the frames of tally.
func (s *Secure) Receive() <-chan []byte { return s.frames }

// Close ends the carrier, and the one below.
func (s *Secure) Close() error {
	s.mu.Lock()
	s.closed = true
	s.timer.Stop()
	s.mu.Unlock()
	s.stop()
	return s.under.Close()
}

// Cable makes an end of a Net the carrier below the one of tally. address
// is that of the player, or "" for a radio.
func Cable(e link.Carrier, address string) secure.Below {
	c := below{Carrier: e}
	c.frames, c.stop = secure.Pipe(e.Receive(), func(b []byte) (secure.Frame, bool) {
		return secure.Frame{Bytes: b, Cable: address, Reply: e.Send}, b != nil
	})
	return c
}

type below struct {
	link.Carrier
	frames <-chan secure.Frame
	stop   func()
}

func (c below) Receive() <-chan secure.Frame { return c.frames }

func (c below) Close() error {
	c.stop()
	return c.Carrier.Close()
}

// Memory is a secure.Store with no file.
type Memory struct {
	mu   sync.Mutex
	Key  *secure.Key
	Fail error
}

func (m *Memory) Load() (*secure.Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Key, m.Fail
}

func (m *Memory) Save(k secure.Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail == nil {
		m.Key = &k
	}
	return m.Fail
}
