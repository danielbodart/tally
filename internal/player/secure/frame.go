// Package secure seals the frames between tally and a player: nobody else
// can read, change or repeat them. It is a link.Carrier on top of another
// one, so the session (package link) knows nothing of it. The other side is
// remote/src/secure.zig. docs/harmony-remote.md, "The secure link", has the
// threats, the design and the reasons.
//
// Each remote shares one key with tally. A handshake of two frames makes
// new keys for a session, one for each direction. A sealed frame is:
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
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"

	"github.com/danielbodart/tally/internal/player/wire"
)

// Key is a key of a remote, or of one direction of a session.
type Key [16]byte

// String keeps a key out of a log.
func (Key) String() string { return "(a key)" }

// The forms of a sealed frame, in the high bits of the first byte. The
// first byte of a handshake frame has the high bit off, and is not a type
// of wire: an old program that does not encrypt sends those.
const (
	formMessage = 0x80
	formPart    = 0xc0

	kindOpen   = 0x21
	kindAccept = 0x22
	kindPair   = 0x23
	labelKeys  = 0x24 // no frame has it
)

const (
	head, tagSize = 2, 8
	// The counter in a frame has 14 bits. The other bits come from the last
	// frame, at most half a round away.
	round = 1 << 14
	// window is how many frames late a frame can come.
	window = 64

	openSize   = 1 + 16 + tagSize
	acceptSize = 1 + 16 + tagSize
	pairSize   = 1 + 16
)

// Sender seals the frames of one direction of a session.
type Sender struct {
	key  Key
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
	key Key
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

// mac is what the shared key is for: the tags and the keys of a handshake.
func mac(key Key, label byte, fresh ...[16]byte) [32]byte {
	h := hmac.New(sha256.New, key[:])
	h.Write([]byte{label})
	for _, f := range fresh {
		h.Write(f[:])
	}
	return [32]byte(h.Sum(nil))
}

func handshake(kind byte, value [16]byte, tag [32]byte) []byte {
	return append(append([]byte{kind}, value[:]...), tag[:tagSize]...)
}

// read gives the value of a handshake frame. ok is false if the kind or
// the size is wrong.
func read(kind byte, size int, b []byte) (value [16]byte, tag []byte, ok bool) {
	if len(b) != size || b[0] != kind {
		return value, nil, false
	}
	return [16]byte(b[1:17]), b[17:], true
}

// Open is the first frame of a handshake, from the player. ours is fresh:
// it is never the same twice for one key. Its first 8 bytes are a number
// that only goes up, and byte 8 is wire.Version. So the version is also in
// the keys of the session.
func Open(key Key, ours [16]byte) []byte { return handshake(kindOpen, ours, mac(key, kindOpen, ours)) }

// opens tells if an Open has this key.
func opens(key Key, b []byte) bool {
	theirs, tag, ok := read(kindOpen, openSize, b)
	want := mac(key, kindOpen, theirs)
	return ok && subtle.ConstantTimeCompare(tag, want[:tagSize]) == 1
}

// accept is the answer of tally. ours is random.
func accept(key Key, theirs, ours [16]byte) []byte {
	return handshake(kindAccept, ours, mac(key, kindAccept, theirs, ours))
}

// Accepted gives the two ends of the session for the player, if the frame
// is the answer to its Open.
func Accepted(key Key, ours [16]byte, b []byte) (*Sender, *Receiver, bool) {
	theirs, tag, ok := read(kindAccept, acceptSize, b)
	want := mac(key, kindAccept, ours, theirs)
	if !ok || subtle.ConstantTimeCompare(tag, want[:tagSize]) != 1 {
		return nil, nil, false
	}
	up, down := sessionKeys(key, ours, theirs)
	return &Sender{key: up}, &Receiver{key: down}, true
}

// sessionKeys gives the keys to tally and to the player.
func sessionKeys(key Key, player, tally [16]byte) (up, down Key) {
	b := mac(key, labelKeys, player, tally)
	return Key(b[:16]), Key(b[16:])
}

// Pair is the frame that gives a player its key, over the cable only.
func pair(key Key) []byte { return append([]byte{kindPair}, key[:]...) }

// Paired gives the key of such a frame.
func Paired(b []byte) (Key, bool) {
	k, _, ok := read(kindPair, pairSize, b)
	return Key(k), ok
}
