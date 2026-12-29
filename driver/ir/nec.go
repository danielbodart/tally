package ir

// NEC. A frame is a 9 ms mark, a 4.5 ms space, then 32 bits LSB first
// (the address, its inverse or a second address byte, the command and
// its inverse), and a last 562 µs mark. A bit is a 562 µs mark, then a
// 562 µs space (0) or a 1687 µs space (1). While a key is held, the
// remote sends a repeat frame: a 9 ms mark, a 2.25 ms space and a mark.

const (
	necMark  = 562
	necZero  = 562
	necOne   = 1687
	necLead  = 9000
	necSpace = 4500
	necRep   = 2250
)

// necBytes gives the four bytes of a NEC code, in the order they go out,
// as the Linux kernel makes them from a scancode.
func necBytes(c Code) [4]byte {
	v := c.Value
	switch c.Protocol.Bits {
	case 16:
		a, cmd := byte(v>>8), byte(v)
		return [4]byte{a, ^a, cmd, ^cmd}
	case 24:
		cmd := byte(v)
		return [4]byte{byte(v >> 16), byte(v >> 8), cmd, ^cmd}
	}
	return [4]byte{byte(v >> 16), byte(v >> 24), byte(v), byte(v >> 8)}
}

func necFrame(c Code) []uint32 {
	out := []uint32{necLead, necSpace}
	for _, b := range necBytes(c) {
		for i := range 8 {
			s := uint32(necZero)
			if b>>i&1 == 1 {
				s = necOne
			}
			out = append(out, necMark, s)
		}
	}
	return append(out, necMark)
}

func necRepeat() []uint32 { return []uint32{necLead, necRep, necMark} }

// decodeNEC reads a NEC frame. A repeat frame is not a code.
func decodeNEC(p []uint32) (Code, bool) {
	if len(p) != 67 || !near(p[0], 7000, 11000) || !near(p[1], 3500, 5500) {
		return Code{}, false
	}
	var b [4]byte
	for i := range 32 {
		m, s := p[2+2*i], p[3+2*i]
		if !near(m, 300, 900) || !near(s, 300, 2300) {
			return Code{}, false
		}
		if s > 1100 {
			b[i/8] |= 1 << (i % 8)
		}
	}
	if !near(p[66], 300, 900) {
		return Code{}, false
	}
	// The scancode, as the Linux kernel gives it.
	switch {
	case b[2]^b[3] != 0xff:
		return Code{Protocol: Protocol{NEC, 0, 32},
			Value: uint32(b[1])<<24 | uint32(b[0])<<16 | uint32(b[3])<<8 | uint32(b[2])}, true
	case b[0]^b[1] != 0xff:
		return Code{Protocol: Protocol{NEC, 0, 24}, Value: uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])}, true
	}
	return Code{Protocol: Protocol{NEC, 0, 16}, Value: uint32(b[0])<<8 | uint32(b[2])}, true
}

// isNECRepeat tells if p is a NEC repeat frame.
func isNECRepeat(p []uint32) bool {
	return len(p) == 3 && near(p[0], 7000, 11000) && near(p[1], 1800, 2700) && near(p[2], 300, 900)
}
