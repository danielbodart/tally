package streamdeck

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"
)

// unhex reads hex with spaces, for packets that are easy to compare with
// the tables of the Elgato HID reference.
func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func payload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + 1)
	}
	return b
}

// checkReport compares the header of a report, its data and the zeros
// after the data.
func checkReport(t *testing.T, r []byte, header string, data []byte) {
	t.Helper()
	h := unhex(t, header)
	if len(r) != reportSize {
		t.Fatalf("report has %d bytes, want %d", len(r), reportSize)
	}
	if !bytes.Equal(r[:len(h)], h) {
		t.Fatalf("header\n got % x\nwant % x", r[:len(h)], h)
	}
	if !bytes.Equal(r[len(h):len(h)+len(data)], data) {
		t.Fatalf("data differs")
	}
	for i, c := range r[len(h)+len(data):] {
		if c != 0 {
			t.Fatalf("byte %d after the data is %#x, want 0", len(h)+len(data)+i, c)
		}
	}
}

// Update Button Image: 02 07 <key> <last> <size16> <part16> <data>, 1016
// data bytes in each 1024-byte report.
func TestKeyReports(t *testing.T) {
	data := payload(2500) // 1016 + 1016 + 468
	rs, err := keyReports(Plus(), 5, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 3 {
		t.Fatalf("got %d reports, want 3", len(rs))
	}
	checkReport(t, rs[0], "02 07 05 00 f8 03 00 00", data[:1016])
	checkReport(t, rs[1], "02 07 05 00 f8 03 01 00", data[1016:2032])
	checkReport(t, rs[2], "02 07 05 01 d4 01 02 00", data[2032:])
}

func TestKeyReportsExactFit(t *testing.T) {
	data := payload(1016)
	rs, err := keyReports(Plus(), 0, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 {
		t.Fatalf("got %d reports, want 1", len(rs))
	}
	checkReport(t, rs[0], "02 07 00 01 f8 03 00 00", data)

	rs, err = keyReports(Plus(), 7, payload(1017))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 {
		t.Fatalf("got %d reports, want 2", len(rs))
	}
	checkReport(t, rs[1], "02 07 07 01 01 00 01 00", payload(1017)[1016:])
}

// Update Partial Window Image: 02 0c <x16> <y16> <w16> <h16> <last>
// <part16> <size16> <reserved> <data>, 1008 data bytes in each report.
func TestStripReports(t *testing.T) {
	data := payload(1020) // 1008 + 12
	rs, err := stripReports(Plus(), image.Rect(600, 0, 800, 100), data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 {
		t.Fatalf("got %d reports, want 2", len(rs))
	}
	checkReport(t, rs[0], "02 0c 58 02 00 00 c8 00 64 00 00 00 00 f0 03 00", data[:1008])
	checkReport(t, rs[1], "02 0c 58 02 00 00 c8 00 64 00 01 01 00 0c 00 00", data[1008:])
}

func TestImageRefusals(t *testing.T) {
	for _, key := range []int{-1, 8} {
		if _, err := keyReports(Plus(), key, payload(10)); err == nil {
			t.Errorf("key %d: no error", key)
		}
	}
	if _, err := keyReports(Plus(), 0, nil); err == nil {
		t.Error("empty image: no error")
	}
	for _, r := range []image.Rectangle{
		image.Rect(0, 0, 0, 0),
		image.Rect(700, 0, 900, 100),
		image.Rect(0, 0, 200, 101),
		image.Rect(-1, 0, 199, 100),
	} {
		if _, err := stripReports(Plus(), r, payload(10)); err == nil {
			t.Errorf("region %v: no error", r)
		}
	}
	if _, err := stripReports(Plus(), image.Rect(0, 0, 800, 100), payload(10)); err != nil {
		t.Errorf("whole strip: %v", err)
	}
}

func TestFeatureReports(t *testing.T) {
	pad := func(s string) []byte {
		b := make([]byte, 32)
		copy(b, unhex(t, s))
		return b
	}
	b, err := brightnessReport(70)
	if err != nil || !bytes.Equal(b, pad("03 08 46")) {
		t.Errorf("brightness 70: % x, %v", b, err)
	}
	for _, p := range []int{-1, 101} {
		if _, err := brightnessReport(p); err == nil {
			t.Errorf("brightness %d: no error", p)
		}
	}
	if b := logoReport(); !bytes.Equal(b, pad("03 02")) {
		t.Errorf("logo: % x", b)
	}
	b, err = sleepReport(300)
	if err != nil || !bytes.Equal(b, pad("03 0d 2c 01 00 00")) {
		t.Errorf("sleep 300: % x, %v", b, err)
	}
	// The report of clearPanel of @elgato-stream-deck/core, 6 bytes.
	if b := fillKeysReport(color.RGBA{A: 255}); !bytes.Equal(b, unhex(t, "03 05 00 00 00 00")) {
		t.Errorf("fill keys black: % x", b)
	}
	if b := fillKeysReport(color.RGBA{R: 1, G: 2, B: 3}); !bytes.Equal(b, unhex(t, "03 05 01 02 03 00")) {
		t.Errorf("fill keys: % x", b)
	}
	b, err = fillKeyReport(Plus(), 3, color.RGBA{R: 0xff, G: 0x10, B: 0x20})
	if err != nil || !bytes.Equal(b, unhex(t, "03 06 03 ff 10 20")) {
		t.Errorf("fill key: % x, %v", b, err)
	}
	if _, err := fillKeyReport(Plus(), 8, color.RGBA{}); err == nil {
		t.Error("fill key 8: no error")
	}
}

func TestParseString(t *testing.T) {
	// Firmware (AP2): 05 <len 0c> <checksum32> <8 ASCII bytes>.
	fw := make([]byte, 32)
	copy(fw, append(unhex(t, "05 0c 11 22 33 44"), "1.00.008"...))
	if s, err := parseString(fw, 6); err != nil || s != "1.00.008" {
		t.Errorf("firmware: %q, %v", s, err)
	}
	// Serial: 06 <len 0c> <12 ASCII bytes>.
	sn := make([]byte, 32)
	copy(sn, append(unhex(t, "06 0c"), "A00SA1234567"...))
	if s, err := parseString(sn, 2); err != nil || s != "A00SA1234567" {
		t.Errorf("serial: %q, %v", s, err)
	}
	// A length past the end is cut.
	if s, err := parseString(append(unhex(t, "06 20"), "AB"...), 2); err != nil || s != "AB" {
		t.Errorf("short: %q, %v", s, err)
	}
	if _, err := parseString([]byte{6}, 2); err == nil {
		t.Error("one byte: no error")
	}
}

func TestModelByUSB(t *testing.T) {
	m, ok := ModelByUSB(0x0fd9, 0x0084)
	if !ok || m != Plus() || !m.Supported() {
		t.Errorf("plus: %+v %v", m, ok)
	}
	m, ok = ModelByUSB(0x0fd9, 0x0080)
	if !ok || m.ID != "original-mk2" || m.Supported() {
		t.Errorf("mk2: %+v %v", m, ok)
	}
	if _, ok := ModelByUSB(0x0fd9, 0x1234); ok {
		t.Error("unknown product: found")
	}
	if _, ok := ModelByUSB(0x046d, 0x0084); ok {
		t.Error("other vendor: found")
	}
}

func TestEventKindString(t *testing.T) {
	if s := Swipe.String(); s != "Swipe" {
		t.Errorf("Swipe: %q", s)
	}
	if s := EventKind(42).String(); s != "EventKind(42)" {
		t.Errorf("42: %q", s)
	}
}

var at = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
