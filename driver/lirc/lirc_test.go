package lirc

import "testing"

func TestFeatures(t *testing.T) {
	// The features of an MCE USB unit (mceusb): send, carrier, mask,
	// mode2 receive and more.
	f := CanSendPulse | CanSetSendCarrier | CanSetTransmitterMask | CanRecMode2 | CanSetRecTimeout | 0x8
	if got := f.String(); got != "send-pulse set-send-carrier set-transmitter-mask rec-mode2 set-rec-timeout 0x00000008" {
		t.Errorf("%q", got)
	}
	if !f.Has(CanSendPulse|CanSetSendCarrier) || f.Has(CanSetSendDutyCycle) {
		t.Error("Has")
	}
	if Features(0).String() != "none" {
		t.Error("none")
	}
}

func TestSample(t *testing.T) {
	for _, c := range []struct {
		s      Sample
		kind   Kind
		signed int
	}{
		{0x01000a68, Pulse, 2664},
		{0x00000378, Space, -888},
		{0x030186a0, Timeout, -100000},
		{0x02008ca0, Frequency, 0},
	} {
		if c.s.Kind() != c.kind || c.s.Signed() != c.signed {
			t.Errorf("%08x: %v %d", uint32(c.s), c.s.Kind(), c.s.Signed())
		}
	}
	if NewSample(Pulse, 2664) != 0x01000a68 {
		t.Error("NewSample")
	}
}
