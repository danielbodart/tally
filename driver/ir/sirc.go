package ir

// Sony SIRC. A frame is a 2.4 ms mark, then the bits LSB first, each a
// mark of 1.2 ms (1) or 0.6 ms (0) after a 0.6 ms space: the 7 bits of
// the function, then the device (5 bits; 8 bits in SIRC-15), then the
// subdevice in SIRC-20 (8 bits). The value is device << 16 |
// subdevice << 8 | function, as the Linux kernel gives it.

const (
	sircLead  = 2400
	sircSpace = 600
	sircZero  = 600
	sircOne   = 1200
)

// sircBits gives the bits of a code, in the order they go out.
func sircBits(c Code) (v uint32, n int) {
	fn, dev, sub := c.Value&0x7f, c.Value>>16&0xff, c.Value>>8&0xff
	switch c.Protocol.Bits {
	case 12:
		return fn | dev&0x1f<<7, 12
	case 15:
		return fn | dev<<7, 15
	}
	return fn | dev&0x1f<<7 | sub<<12, 20
}

func sircFrame(c Code) []uint32 {
	v, n := sircBits(c)
	out := []uint32{sircLead}
	for i := range n {
		m := uint32(sircZero)
		if v>>i&1 == 1 {
			m = sircOne
		}
		out = append(out, sircSpace, m)
	}
	return out
}

// decodeSIRC reads a SIRC frame.
func decodeSIRC(p []uint32) (Code, bool) {
	if len(p) < 3 || len(p)%2 == 0 || !near(p[0], 1900, 3000) {
		return Code{}, false
	}
	var v uint32
	n := 0
	for i := 1; i < len(p); i += 2 {
		s, m := p[i], p[i+1]
		if !near(s, 300, 900) || !near(m, 300, 1600) {
			return Code{}, false
		}
		if m > 900 {
			v |= 1 << n
		}
		n++
	}
	fn := v & 0x7f
	switch n {
	case 12:
		return Code{Protocol: Protocol{SIRC, 0, 12}, Value: (v>>7&0x1f)<<16 | fn}, true
	case 15:
		return Code{Protocol: Protocol{SIRC, 0, 15}, Value: (v>>7&0xff)<<16 | fn}, true
	case 20:
		return Code{Protocol: Protocol{SIRC, 0, 20}, Value: (v>>7&0x1f)<<16 | (v>>12&0xff)<<8 | fn}, true
	}
	return Code{}, false
}
