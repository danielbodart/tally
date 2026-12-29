// Package ir encodes and decodes infrared (IR) remote control codes. It
// is pure: it does no I/O, so it works on every system. driver/lirc
// sends and receives the pulses on Linux.
//
// A pulse train is a list of durations in microseconds (µs): a mark (IR
// on), a space (IR off), a mark, and so on. A frame starts and ends with
// a mark. A remote sends one press as one or more frames, with a gap
// between them.
//
// The protocols and their values follow the scancodes of the Linux
// kernel and ir-ctl:
//
//	rc6-0-16                 RC6 mode 0, 16 bits: address << 8 | command
//	rc6-6-20 ... rc6-6-32    RC6 mode 6, 20, 24, 28 or 32 bits
//	nec                      NEC: address << 8 | command
//	necx                     extended NEC: address (16 bits) << 8 | command
//	nec32                    NEC with 32 free bits
//	sirc-12, -15, -20        Sony SIRC: device << 16 | subdevice << 8 | function
//
// The package also reads raw pulse lists and Pronto hex (ParseRaw,
// ParsePronto). Decode finds the code of a received frame.
package ir

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Family is a group of protocols with one shape of pulses.
type Family int

const (
	RC6 Family = iota + 1
	NEC
	SIRC
)

// Protocol is one IR protocol. The zero Protocol is not valid.
type Protocol struct {
	Family Family
	// Mode is the RC6 mode, 0 or 6.
	Mode int
	// Bits is the number of bits of the value: 16, 20, 24, 28 or 32
	// for RC6; 16 (nec), 24 (necx) or 32 (nec32) for NEC; 12, 15 or 20
	// for SIRC.
	Bits int
}

// The protocols of this package, by name.
var protocols = []Protocol{
	{RC6, 0, 16}, {RC6, 6, 20}, {RC6, 6, 24}, {RC6, 6, 28}, {RC6, 6, 32},
	{NEC, 0, 16}, {NEC, 0, 24}, {NEC, 0, 32},
	{SIRC, 0, 12}, {SIRC, 0, 15}, {SIRC, 0, 20},
}

// Names gives the names of all protocols, for an error message.
func Names() []string {
	out := make([]string, len(protocols))
	for i, p := range protocols {
		out[i] = p.String()
	}
	return out
}

// ParseProtocol reads a protocol name, such as "rc6-6-28" or "nec".
func ParseProtocol(s string) (Protocol, error) {
	for _, p := range protocols {
		if p.String() == s {
			return p, nil
		}
	}
	return Protocol{}, fmt.Errorf("ir: unknown protocol %q; expected one of %s", s, strings.Join(Names(), ", "))
}

func (p Protocol) String() string {
	switch p.Family {
	case RC6:
		return "rc6-" + strconv.Itoa(p.Mode) + "-" + strconv.Itoa(p.Bits)
	case NEC:
		switch p.Bits {
		case 16:
			return "nec"
		case 24:
			return "necx"
		case 32:
			return "nec32"
		}
	case SIRC:
		return "sirc-" + strconv.Itoa(p.Bits)
	}
	return "unknown"
}

// valid tells if p is one of the protocols of this package.
func (p Protocol) valid() bool {
	for _, q := range protocols {
		if p == q {
			return true
		}
	}
	return false
}

// Carrier is the usual carrier of the protocol, in Hz.
func (p Protocol) Carrier() int {
	switch p.Family {
	case RC6:
		return 36000
	case SIRC:
		return 40000
	}
	return 38000
}

// Frames is the usual number of frames of one press: 3 for SIRC,
// which devices need, else 1.
func (p Protocol) Frames() int {
	if p.Family == SIRC {
		return 3
	}
	return 1
}

// max gives the largest value of the protocol.
func (p Protocol) max() uint64 {
	switch p.Family {
	case NEC:
		return 1<<p.Bits - 1
	case SIRC:
		switch p.Bits {
		case 12:
			return 0x1f<<16 | 0x7f
		case 15:
			return 0xff<<16 | 0x7f
		}
		return 0x1f<<16 | 0xff<<8 | 0x7f
	}
	return 1<<p.Bits - 1
}

// digits is the number of hex digits of a value of the protocol.
func (p Protocol) digits() int {
	if p.Family == SIRC {
		return 6
	}
	return (p.Bits + 3) / 4
}

// Code is one key of a remote: a protocol and a value.
type Code struct {
	Protocol Protocol
	Value    uint32
	// Toggle is the toggle bit of RC6: a remote flips it at each new
	// press. Many devices ignore it.
	Toggle bool
}

// ParseCode reads a protocol name and a value, such as "rc6-6-28" and
// "0x0081A0C". The value is hex with 0x, or decimal.
func ParseCode(protocol, value string) (Code, error) {
	p, err := ParseProtocol(protocol)
	if err != nil {
		return Code{}, err
	}
	v, err := strconv.ParseUint(value, 0, 32)
	if err != nil {
		return Code{}, fmt.Errorf("ir: %q is not a number such as 0x0081A0C", value)
	}
	c := Code{Protocol: p, Value: uint32(v)}
	return c, c.check()
}

// check tells if the value fits the protocol.
func (c Code) check() error {
	if !c.Protocol.valid() {
		return errors.New("ir: unknown protocol " + c.Protocol.String())
	}
	if uint64(c.Value)&^c.Protocol.max() != 0 {
		return fmt.Errorf("ir: 0x%X does not fit %s", c.Value, c.Protocol)
	}
	return nil
}

// String gives the protocol and the value as ParseCode reads them:
// "rc6-6-28 0x0081A0C".
func (c Code) String() string {
	return fmt.Sprintf("%s 0x%0*X", c.Protocol, c.Protocol.digits(), c.Value)
}

// Frame gives the pulses of one frame of the code.
func (c Code) Frame() ([]uint32, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	switch c.Protocol.Family {
	case RC6:
		return rc6Frame(c), nil
	case NEC:
		return necFrame(c), nil
	}
	return sircFrame(c), nil
}

// Signal gives one press of the code as n frames, on the usual carrier
// of the protocol. n < 1 is the usual number of frames
// (Protocol.Frames). NEC sends the full frame once, then repeat frames,
// as a remote does while a key is held.
func (c Code) Signal(n int) (Signal, error) {
	f, err := c.Frame()
	if err != nil {
		return Signal{}, err
	}
	if n < 1 {
		n = c.Protocol.Frames()
	}
	s := Signal{Carrier: c.Protocol.Carrier()}
	for i := range n {
		p := f
		if i > 0 && c.Protocol.Family == NEC {
			p = necRepeat()
		}
		s.Frames = append(s.Frames, Frame{Pulses: p, Gap: gap(c.Protocol, p)})
	}
	return s, nil
}

// The spaces between two frames.
const (
	// rc6Gap is the space after an RC6 frame. The Sky puck takes frames
	// 100 ms apart (tested).
	rc6Gap = 100 * time.Millisecond
	// necPeriod and sircPeriod are the times from the start of one
	// frame to the start of the next.
	necPeriod  = 108 * time.Millisecond
	sircPeriod = 45 * time.Millisecond
	// RawGap is the usual space after a frame of a raw code.
	RawGap = 100 * time.Millisecond
)

// gap gives the space after the frame p of protocol pr.
func gap(pr Protocol, p []uint32) time.Duration {
	period := necPeriod
	switch pr.Family {
	case RC6:
		return rc6Gap
	case SIRC:
		period = sircPeriod
	}
	return max(period-Duration(p), 10*time.Millisecond)
}

// Signal is what an emitter sends for one press: the carrier and the
// frames.
type Signal struct {
	// Carrier is the frequency of the IR light while a mark lasts, in Hz.
	Carrier int
	Frames  []Frame
}

// Frame is one frame of a signal.
type Frame struct {
	// Pulses are the marks and spaces, in µs. It starts and ends with a
	// mark, so its length is odd.
	Pulses []uint32
	// Gap is the space after the frame, before the next one. The gap of
	// the last frame is the quiet time before the next press, so two
	// presses do not merge into one.
	Gap time.Duration
}

// Repeat gives n frames of one pulse train, gap apart, on carrier.
func Repeat(pulses []uint32, carrier, n int, gap time.Duration) Signal {
	s := Signal{Carrier: carrier}
	for range max(n, 1) {
		s.Frames = append(s.Frames, Frame{Pulses: pulses, Gap: gap})
	}
	return s
}

// Duration gives the length of a pulse train.
func Duration(p []uint32) time.Duration {
	var us uint64
	for _, d := range p {
		us += uint64(d)
	}
	return time.Duration(us) * time.Microsecond
}

// runs turns levels of a fixed unit into a pulse train: the lengths of
// the runs of marks and spaces, in µs. It starts at the first mark and
// ends at the last mark.
func runs(levels []bool, unit uint32) []uint32 {
	var out []uint32
	for i := 0; i < len(levels); {
		j := i
		for j < len(levels) && levels[j] == levels[i] {
			j++
		}
		if levels[i] || len(out) > 0 {
			out = append(out, uint32(j-i)*unit)
		}
		i = j
	}
	if len(out)%2 == 0 && len(out) > 0 {
		out = out[:len(out)-1]
	}
	return out
}

// near tells if d is from lo to hi µs.
func near(d, lo, hi uint32) bool { return d >= lo && d <= hi }
