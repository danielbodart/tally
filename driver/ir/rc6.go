package ir

// RC6 (Philips). One time unit is 444 µs. A frame is:
//
//	leader    6 units mark, 2 units space
//	start     1, one unit per half
//	mode      3 bits, MSB first
//	trailer   the toggle bit, two units per half
//	data      the value, MSB first
//
// A bit is Manchester coded: 1 is a mark then a space, 0 is a space then
// a mark. The Linux kernel encodes mode 6 with 20, 24 and 32 bits only;
// the Sky puck needs 28 bits, so this package makes the pulses itself.

// rc6Unit is the time unit of RC6, in µs.
const rc6Unit = 444

// rc6Frame gives the pulses of an RC6 code.
func rc6Frame(c Code) []uint32 {
	lv := make([]bool, 0, 8+2+6+4+2*c.Protocol.Bits)
	for i := range 8 {
		lv = append(lv, i < 6)
	}
	bit := func(b bool, w int) {
		for range w {
			lv = append(lv, b)
		}
		for range w {
			lv = append(lv, !b)
		}
	}
	bit(true, 1)
	for i := 2; i >= 0; i-- {
		bit(c.Protocol.Mode>>i&1 == 1, 1)
	}
	bit(c.Toggle, 2)
	for i := c.Protocol.Bits - 1; i >= 0; i-- {
		bit(c.Value>>i&1 == 1, 1)
	}
	return runs(lv, rc6Unit)
}

// decodeRC6 reads an RC6 frame.
func decodeRC6(p []uint32) (Code, bool) {
	if len(p) < 3 || !near(p[0], 2000, 3300) || !near(p[1], 500, 1300) {
		return Code{}, false
	}
	// The levels after the leader, one per unit, with room at the end
	// for the space of a last 1.
	var lv []bool
	for i, d := range p[2:] {
		n := (d + rc6Unit/2) / rc6Unit
		if n < 1 || n > 3 {
			return Code{}, false
		}
		for range n {
			lv = append(lv, i%2 == 0)
		}
	}
	lv = append(lv, false, false)
	at := 0
	// bit reads one Manchester bit of w units per half.
	bit := func(w int) (b, ok bool) {
		if at+2*w > len(lv) {
			return false, false
		}
		for k := 1; k < w; k++ {
			if lv[at+k] != lv[at] || lv[at+w+k] != lv[at+w] {
				return false, false
			}
		}
		b, ok = lv[at], lv[at] != lv[at+w]
		at += 2 * w
		return b, ok
	}
	if start, ok := bit(1); !ok || !start {
		return Code{}, false
	}
	mode := 0
	for range 3 {
		b, ok := bit(1)
		if !ok {
			return Code{}, false
		}
		mode <<= 1
		if b {
			mode |= 1
		}
	}
	toggle, ok := bit(2)
	if !ok {
		return Code{}, false
	}
	var v uint64
	n := 0
	for hasMark(lv[at:]) {
		b, ok := bit(1)
		if !ok || n == 32 {
			return Code{}, false
		}
		v <<= 1
		if b {
			v |= 1
		}
		n++
	}
	c := Code{Protocol: Protocol{RC6, mode, n}, Value: uint32(v), Toggle: toggle}
	if !c.Protocol.valid() {
		return Code{}, false
	}
	return c, true
}

func hasMark(lv []bool) bool {
	for _, l := range lv {
		if l {
			return true
		}
	}
	return false
}
