package cec

import (
	"bytes"
	"strings"
	"testing"
)

func TestPhysAddr(t *testing.T) {
	for _, s := range []string{"0.0.0.0", "1.0.0.0", "1.1.0.0", "1.6.0.0", "f.f.f.f"} {
		p, err := ParsePhysAddr(s)
		if err != nil || p.String() != s {
			t.Errorf("%s: %v %v", s, p, err)
		}
	}
	if p, _ := ParsePhysAddr("1.1.0.0"); p != 0x1100 {
		t.Errorf("1.1.0.0 = %#x", uint16(p))
	}
	for _, s := range []string{"", "1.1.0", "1.1.0.0.0", "1.10.0.0", "g.0.0.0", "1..0.0"} {
		if _, err := ParsePhysAddr(s); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
}

// The builders give the frames that cec-client sent in the tests of
// docs/av-control.md, with the initiator that Transmit sets.
func TestTheBuilders(t *testing.T) {
	with := func(m Message) string { m.From = Record1; return m.String() }
	for _, c := range []struct {
		m    Message
		want string
	}{
		{Standby(TV), "10:36"},
		{Standby(4), "14:36"},
		{Standby(Broadcast), "1f:36"},
		{ImageViewOn(TV), "10:04"},
		{GivePhysicalAddress(5), "15:83"},
		{GiveDevicePowerStatus(8), "18:8f"},
		{GiveOSDName(0xb), "1b:46"},
		{GiveDeviceVendorID(0), "10:8c"},
		{UserControlPressed(4, KeyPause), "14:44:46"},
		{UserControlReleased(4), "14:45"},
		{SetStreamPath(0x1100), "1f:86:11:00"},
		{ActiveSource(0x1600), "1f:82:16:00"},
		{ReportPowerStatus(4, PowerOn), "14:90:00"},
		{FeatureAbort(4, 0x8d, AbortUnrecognized), "14:00:8d:00"},
	} {
		if got := with(c.m); got != c.want {
			t.Errorf("%s, want %s", got, c.want)
		}
	}
}

func TestTheReaders(t *testing.T) {
	m := func(s string) Message {
		t.Helper()
		x, err := ParseHex(s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	if p, ty, ok := m("4f:84:11:00:04").PhysicalAddress(); !ok || p.String() != "1.1.0.0" || ty != TypePlayback {
		t.Errorf("report physical address: %v %v %v", p, ty, ok)
	}
	if _, _, ok := m("4f:84:11").PhysicalAddress(); ok {
		t.Error("a short report reads")
	}
	for s, want := range map[string]Power{"01:90:00": PowerOn, "01:90:01": PowerStandby, "01:90:02": PowerWarming, "01:90:03": PowerCooling} {
		if p, ok := m(s).PowerStatus(); !ok || p != want {
			t.Errorf("%s: %v %v", s, p, ok)
		}
	}
	if n, ok := m("41:47:53:6b:79").OSDName(); !ok || n != "Sky" {
		t.Errorf("osd name %q %v", n, ok)
	}
	if v, ok := m("4f:87:08:00:46").VendorID(); !ok || v != 0x080046 {
		t.Errorf("vendor %#x %v", v, ok)
	}
	for _, s := range []string{"4f:82:11:00", "4f:9d:11:00", "0f:86:11:00", "5f:81:11:00"} {
		if p, ok := m(s).Path(); !ok || p != 0x1100 {
			t.Errorf("%s: %v %v", s, p, ok)
		}
	}
	if _, ok := m("4f:84:11:00").Path(); ok {
		t.Error("a report reads as a path")
	}
	if a, b, ok := m("5f:80:11:00:14:00").RoutingChange(); !ok || a != 0x1100 || b != 0x1400 {
		t.Errorf("routing change %v %v %v", a, b, ok)
	}
	if o, r, ok := m("41:00:44:00").FeatureAborted(); !ok || o != OpUserControlPressed || r != AbortUnrecognized {
		t.Errorf("feature abort %v %v %v", o, r, ok)
	}
	if _, ok := m("01").Opcode(); ok {
		t.Error("a poll has an opcode")
	}
}

func TestParseHex(t *testing.T) {
	for _, s := range []string{"1f:86:11:00", "1F:86:11:00", "1f861100"} {
		m, err := ParseHex(s)
		if err != nil || m.From != 1 || m.To != Broadcast || !bytes.Equal(m.Data, []byte{0x86, 0x11, 0x00}) {
			t.Errorf("%s: %+v %v", s, m, err)
		}
	}
	for _, s := range []string{"", "1", "1g", "10:36:" + strings.Repeat("00:", 15) + "00"} {
		if _, err := ParseHex(s); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
}

// A follower answers the power poll with "on", and aborts a request
// that it does not do. It never answers a broadcast or a reply.
func TestAnswer(t *testing.T) {
	m := func(s string) Message { x, _ := ParseHex(s); return x }
	for _, c := range []struct{ in, want string }{
		{"41:8f", "14:90:00"},
		{"41:8d:01", "14:00:8d:00"},
		{"41:44:44", "14:00:44:00"},
		{"41:1a:01", "14:00:1a:00"},
		{"41:89:01:02", "14:00:89:00"},
		{"41:90:00", ""},
		{"41:7a:20", ""},
		{"41:a6:00", ""},
		{"41:8e:00", ""},
		{"41:1b:11", ""},
		{"41:07:00", ""},
		{"41:a3:01:02:03", ""},
		{"41:86:11:00", ""},
		{"41:47:53", ""},
		{"41:00:8f:00", ""},
		{"4f:36", ""},
		{"4f:8f", ""},
		{"42:8f", ""},
		{"41", ""},
	} {
		a, ok := Answer(m(c.in), Record1)
		got := ""
		if ok {
			a.From = Record1
			got = a.String()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseKey(t *testing.T) {
	for s, want := range map[string]Key{"play": KeyPlay, "pause": KeyPause, "power-on": KeyPowerOn, "7": 0x27, "0x44": 0x44} {
		if k, err := ParseKey(s); err != nil || k != want {
			t.Errorf("%s: %#x %v", s, k, err)
		}
	}
	if _, err := ParseKey("jump"); err == nil || !strings.Contains(err.Error(), `unknown key "jump"`) {
		t.Errorf("jump: %v", err)
	}
}
