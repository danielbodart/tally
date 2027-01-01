// Package secure seals the frames between tally and a player: nobody else
// can read, change or repeat them. It is a link.Carrier on top of another
// one, so the session (package link) knows nothing of it. The other side is
// remote/src/secure.zig. docs/harmony-remote.md, "The secure link", has the
// threats, the design and the reasons.
//
// Each remote shares one key with tally. A handshake of the Noise Protocol
// Framework (noise.go) makes new keys for a session, one for each
// direction. A sealed frame is:
//
//	2 bytes      the form, 2 bits, and the last 14 bits of the counter, big endian
//	3..15 bytes  the encrypted frame
//	8 bytes      the tag
//
// The form of a Part is its type, so the type does not go. The nonce of
// Ascon-AEAD128 is the form and the whole counter, so the tag also covers
// the first 2 bytes.
//
// An update of the program goes through this too (package frozen). So the
// handshake and the sealed frame never change, or a remote with an older
// program needs SSH again.
package secure

import (
	"crypto/subtle"
	"encoding/binary"

	"github.com/danielbodart/tally/internal/player/wire"
)

// Key is the key that a remote shares with tally.
type Key [32]byte

// String keeps a key out of a log.
func (Key) String() string { return "(a key)" }

// sealKey is the key of one direction of a session.
type sealKey [16]byte

func (sealKey) String() string { return "(a key)" }

// The forms of a sealed frame, in the high bits of the first byte. The
// first byte of a handshake frame has the high bit off, and is not a type
// of wire: an old program that does not encrypt sends those.
const (
	formMessage = 0x80
	formPart    = 0xc0
)

const (
	head, tagSize = 2, 8
	// The counter in a frame has 14 bits. The other bits come from the last
	// frame, at most half a round away.
	round = 1 << 14
	// window is how many frames late a frame can come.
	window = 64
)

// Sender seals the frames of one direction of a session.
type Sender struct {
	key  sealKey
	next uint64 // the counter: no two frames of a key have the same one
}

// Seal gives the sealed frame.
func (s *Sender) Seal(frame []byte) []byte {
	form := byte(formMessage)
	if wire.Type(frame[0]) == wire.TypePart {
		form, frame = formPart, frame[1:]
	}
	n := s.next
	s.next++
	b := make([]byte, head+len(frame), head+len(frame)+tagSize)
	binary.BigEndian.PutUint16(b, uint16(form)<<8|uint16(n%round))
	tag := ascon((*[16]byte)(&s.key), nonce(form, n), b[head:], frame, false)
	return append(b, tag[:tagSize]...)
}

func nonce(form byte, counter uint64) *[16]byte {
	n := [16]byte{form}
	binary.LittleEndian.PutUint64(n[8:], counter)
	return &n
}

// Receiver opens the frames of one direction of a session.
type Receiver struct {
	key sealKey
	// top is the counter after the newest frame, and bit i of seen is the
	// frame i+1 before it.
	top, seen uint64
}

// Open gives the frame. It is false for a frame that the other side did
// not seal, or that came before.
func (r *Receiver) Open(b []byte) ([]byte, bool) {
	if len(b) < head+tagSize || b[0]&formMessage == 0 {
		return nil, false
	}
	form := b[0] & formPart
	if form == formMessage && len(b) == head+tagSize {
		return nil, false // no message is empty
	}
	n := nearest(r.top, uint64(binary.BigEndian.Uint16(b))%round)
	if n < r.top && (r.top-n > window || r.seen>>(r.top-n-1)&1 != 0) {
		return nil, false
	}
	text, tag := b[head:len(b)-tagSize], b[len(b)-tagSize:]
	out := make([]byte, 1+len(text))
	out[0] = byte(wire.TypePart)
	want := ascon((*[16]byte)(&r.key), nonce(form, n), out[1:], text, true)
	if subtle.ConstantTimeCompare(tag, want[:tagSize]) != 1 {
		return nil, false
	}
	if n >= r.top {
		r.seen = r.seen<<(n-r.top+1) | 1 // a shift of 64 or more gives 0
		r.top = n + 1
	} else {
		r.seen |= 1 << (r.top - n - 1)
	}
	if form == formMessage {
		out = out[1:]
	}
	return out, true
}

// nearest gives the counter with these last bits that is nearest to top.
func nearest(top, low uint64) uint64 {
	n := top - top%round + low
	switch {
	case n+round/2 <= top:
		n += round
	case n > top+round/2 && n >= round:
		n -= round
	}
	return n
}
