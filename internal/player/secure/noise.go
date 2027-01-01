package secure

import (
	"bytes"
	"io"

	"github.com/flynn/noise"

	"github.com/danielbodart/tally/internal/player/wire"
)

// The handshake is Noise_NNpsk0_25519_ChaChaPoly_SHA256 of
// https://noiseprotocol.org/noise.html with no change, and the library does
// all of it. This file only cuts its two messages into frames of a radio.
// The payload of Open is the wire.Version of the player. Accept has none.
var (
	suite    = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)
	prologue = []byte("tally-remote")

	openCut   = cut{kind: 0x28, pieces: 3, bytes: 17, size: 32 + 1 + 16, marked: true}
	acceptCut = cut{kind: 0x2b, pieces: 2, bytes: 24, size: 32 + 16}
	pairCut   = cut{kind: 0x2d, pieces: 2, bytes: 16, size: 32, marked: true} // the key, on the cable only
)

// cut tells how a message goes in frames: the kind and the number of the
// piece in one byte, then the bytes of the piece. In a marked one, the first
// byte of the message is between them, so that the pieces of two messages
// do not mix.
type cut struct {
	kind                byte
	pieces, bytes, size int
	marked              bool
}

func (c cut) frames(m []byte) (out [][]byte) {
	for i := range c.pieces {
		f := []byte{c.kind + byte(i)}
		if c.marked {
			f = append(f, m[0])
		}
		out = append(out, append(f, m[i*c.bytes:min((i+1)*c.bytes, c.size)]...))
	}
	return out
}

// piece gives the number of a piece, and where its bytes start.
func (c cut) piece(b []byte) (i, head int, ok bool) {
	if len(b) == 0 || b[0] < c.kind || int(b[0]-c.kind) >= c.pieces {
		return 0, 0, false
	}
	i, head = int(b[0]-c.kind), 1
	if c.marked {
		head = 2
	}
	return i, head, len(b) == head+min(c.bytes, c.size-i*c.bytes)
}

// whole collects the pieces of a message.
type whole struct {
	cut
	got [3][]byte
}

// add gives the message when b is the last piece of it that was not here.
func (w *whole) add(b []byte) []byte {
	i, head, ok := w.piece(b)
	if !ok {
		return nil
	}
	for _, g := range w.got {
		if w.marked && g != nil && g[1] != b[1] {
			w.got = [3][]byte{}
		}
	}
	w.got[i] = bytes.Clone(b)
	var m []byte
	for _, g := range w.got[:w.pieces] {
		if g == nil {
			return nil
		}
		m = append(m, g[head:]...)
	}
	w.got = [3][]byte{}
	return m
}

// begin starts a handshake. random nil is crypto/rand.
func begin(key Key, player bool, random io.Reader) *noise.HandshakeState {
	s, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: suite, Random: random, Pattern: noise.HandshakeNN, Initiator: player,
		Prologue: prologue, PresharedKey: key[:],
	})
	if err != nil {
		panic(err) // the Config is always the same, or there is no random number
	}
	return s
}

// half is the key of Ascon for one direction: the first 16 bytes of the 32
// that Noise gives for it.
func half(c *noise.CipherState) sealKey {
	k := c.UnsafeKey()
	return sealKey(k[:16])
}

// accept reads an Open and makes its Accept, and the ends of the session for
// tally. ok is false if the key is another one.
func accept(key Key, open []byte, random io.Reader) (version byte, answer [][]byte, down Sender, up Receiver, ok bool) {
	s := begin(key, false, random)
	payload, _, _, err := s.ReadMessage(nil, open)
	if err != nil || len(payload) != 1 {
		return 0, nil, down, up, false
	}
	m, toTally, toPlayer, err := s.WriteMessage(nil, nil)
	if err != nil {
		return 0, nil, down, up, false // a public key that no honest player has
	}
	return payload[0], acceptCut.frames(m), Sender{key: half(toPlayer)}, Receiver{key: half(toTally)}, true
}

// Opening is the side of a player in a handshake. The real one is
// remote/src/noise.zig: this one is for the tests.
type Opening struct {
	// Frames is the Open. It can go again until the answer comes.
	Frames [][]byte
	state  *noise.HandshakeState
	answer whole
}

// Open starts a handshake.
func Open(key Key) *Opening { return open(key, wire.Version, nil) }

// OpenAs is Open for a player with another version of the messages.
func OpenAs(key Key, version byte) *Opening { return open(key, version, nil) }

func open(key Key, version byte, random io.Reader) *Opening {
	s := begin(key, true, random)
	m, _, _, err := s.WriteMessage(nil, []byte{version})
	if err != nil {
		panic(err) // no random number
	}
	return &Opening{Frames: openCut.frames(m), state: s, answer: whole{cut: acceptCut}}
}

// Accepted takes a frame, and gives the two ends of the session for the
// player when it is the last one of the answer.
func (o *Opening) Accepted(b []byte) (*Sender, *Receiver, bool) {
	m := o.answer.add(b)
	if m == nil {
		return nil, nil, false
	}
	_, up, down, err := o.state.ReadMessage(nil, m)
	if err != nil {
		return nil, nil, false
	}
	return &Sender{key: half(up)}, &Receiver{key: half(down)}, true
}

// Pairing collects the frames that give a player its key, over the cable
// only.
type Pairing struct{ whole }

// NewPairing starts with no frame.
func NewPairing() *Pairing { return &Pairing{whole{cut: pairCut}} }

// Paired gives the key when b is the last frame of it.
func (p *Pairing) Paired(b []byte) (Key, bool) {
	m := p.add(b)
	if m == nil {
		return Key{}, false
	}
	return Key(m), true
}

// IsPair tells if a frame has a part of a key.
func IsPair(b []byte) bool {
	_, _, ok := pairCut.piece(b)
	return ok
}
