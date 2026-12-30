package secure

import (
	"encoding/binary"
	"math/bits"
)

// ascon is Ascon-AEAD128 of NIST SP 800-232 with no associated data. It
// writes the other text of in to out, which has the same size, and gives
// the tag. Go has no Ascon, and std.crypto of Zig checks only a tag of 16
// bytes, so each side has these few lines (remote/src/secure.zig).
func ascon(key, nonce *[16]byte, out, in []byte, decrypt bool) (tag [16]byte) {
	le := binary.LittleEndian
	k0, k1 := le.Uint64(key[:]), le.Uint64(key[8:])
	s := state{0x00001000808c0001, k0, k1, le.Uint64(nonce[:]), le.Uint64(nonce[8:])}
	s.permute(12)
	s[3] ^= k0
	s[4] ^= k1 ^ 1<<63 // the end of the associated data
	for {
		var text, pad, mask [16]byte
		n := copy(text[:], in)
		if n < 16 {
			pad[n] = 1
		}
		for i := range n {
			mask[i] = 0xff
		}
		for i := range 2 {
			x, m := le.Uint64(text[8*i:]), le.Uint64(mask[8*i:])
			y := x ^ s[i]&m
			if decrypt {
				x = y
			}
			le.PutUint64(text[8*i:], y)
			s[i] ^= x ^ le.Uint64(pad[8*i:])
		}
		copy(out, text[:n])
		if n < 16 {
			break
		}
		s.permute(8)
		in, out = in[16:], out[16:]
	}
	s[2] ^= k0
	s[3] ^= k1
	s.permute(12)
	le.PutUint64(tag[:], s[3]^k0)
	le.PutUint64(tag[8:], s[4]^k1)
	return tag
}

type state [5]uint64

// permute does the last n of the 12 rounds.
func (s *state) permute(n int) {
	a, b, c, d, e := s[0], s[1], s[2], s[3], s[4]
	for i := 12 - n; i < 12; i++ {
		c ^= uint64(0xf0 - 0x0f*i)
		a ^= e
		e ^= d
		c ^= b
		a, b, c, d, e = a^^b&c, b^^c&d, c^^d&e, d^^e&a, e^^a&b
		b ^= a
		a ^= e
		d ^= c
		c = ^c
		a ^= bits.RotateLeft64(a, -19) ^ bits.RotateLeft64(a, -28)
		b ^= bits.RotateLeft64(b, -61) ^ bits.RotateLeft64(b, -39)
		c ^= bits.RotateLeft64(c, -1) ^ bits.RotateLeft64(c, -6)
		d ^= bits.RotateLeft64(d, -10) ^ bits.RotateLeft64(d, -17)
		e ^= bits.RotateLeft64(e, -7) ^ bits.RotateLeft64(e, -41)
	}
	*s = state{a, b, c, d, e}
}
