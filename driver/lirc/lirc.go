// Package lirc is the Linux LIRC API of an IR transceiver, such as the
// MCE USB unit (kernel driver mceusb) at /dev/lirc0. It sends pulses and
// receives mode2 samples, with syscall ioctls only: no cgo and no
// third-party module. It has no package state.
//
// It works on Linux only. On other systems Open gives
// errors.ErrUnsupported. driver/ir makes and reads the pulses.
//
// A write sends one pulse train: a mark, a space, a mark and so on, in
// µs, from a mark to a mark. The kernel sends no more than 500 ms in one
// write, so send each frame of a press in its own write.
package lirc

import (
	"strings"
)

// Features are what a device can do, as LIRC_GET_FEATURES gives them.
type Features uint32

// The features that this package uses, from linux/lirc.h.
const (
	CanSendPulse          Features = 0x00000002
	CanSetSendCarrier     Features = 0x00000100
	CanSetSendDutyCycle   Features = 0x00000200
	CanSetTransmitterMask Features = 0x00000400
	CanRecMode2           Features = 0x00040000
	CanSetRecCarrier      Features = 0x01000000
	CanMeasureCarrier     Features = 0x02000000
	CanUseWidebandRec     Features = 0x04000000
	CanSetRecTimeout      Features = 0x10000000
	CanGetRecResolution   Features = 0x20000000
	CanSetRecCarrierRange Features = 0x80000000
)

var featureNames = []struct {
	f    Features
	name string
}{
	{CanSendPulse, "send-pulse"},
	{CanSetSendCarrier, "set-send-carrier"},
	{CanSetSendDutyCycle, "set-send-duty-cycle"},
	{CanSetTransmitterMask, "set-transmitter-mask"},
	{CanRecMode2, "rec-mode2"},
	{CanSetRecCarrier, "set-rec-carrier"},
	{CanMeasureCarrier, "measure-carrier"},
	{CanUseWidebandRec, "wideband-receiver"},
	{CanSetRecTimeout, "set-rec-timeout"},
	{CanGetRecResolution, "get-rec-resolution"},
	{CanSetRecCarrierRange, "set-rec-carrier-range"},
}

// Has tells if all of g are in f.
func (f Features) Has(g Features) bool { return f&g == g }

// String gives the names of the features, such as "send-pulse
// set-send-carrier", and the other bits in hex.
func (f Features) String() string {
	var out []string
	rest := f
	for _, n := range featureNames {
		if f.Has(n.f) {
			out = append(out, n.name)
			rest &^= n.f
		}
	}
	if rest != 0 {
		out = append(out, "0x"+hex(uint32(rest)))
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, " ")
}

func hex(v uint32) string {
	const digits = "0123456789abcdef"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = digits[v&15]
		v >>= 4
	}
	return string(b)
}

// Kind is the kind of a mode2 sample.
type Kind uint8

const (
	Space     Kind = 0
	Pulse     Kind = 1
	Frequency Kind = 2
	// Timeout is a space with no end yet: the receiver saw no IR for its
	// timeout. It ends a press.
	Timeout  Kind = 3
	Overflow Kind = 4
)

// Sample is one mode2 sample: a kind and a value (µs, or Hz for
// Frequency).
type Sample uint32

func (s Sample) Kind() Kind             { return Kind(s >> 24) }
func (s Sample) Value() uint32          { return uint32(s) & 0x00ffffff }
func NewSample(k Kind, v uint32) Sample { return Sample(uint32(k)<<24 | v&0x00ffffff) }

// Signed gives a pulse as +µs and a space or a timeout as -µs, as
// ir-ctl prints them. Other kinds give 0.
func (s Sample) Signed() int {
	switch s.Kind() {
	case Pulse:
		return int(s.Value())
	case Space, Timeout:
		return -int(s.Value())
	}
	return 0
}
