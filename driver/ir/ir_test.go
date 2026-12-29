package ir

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/testkit"
)

// No goroutine of a test lives on: see testkit.Main.
func TestMain(m *testing.M) { os.Exit(testkit.Main(m)) }

// The pulses of skyir.py, the script that turned on the Sky puck in the
// tests of 29 December 2026.
var skyPower = []uint32{2664, 888, 444, 444, 444, 444, 444, 888, 444, 888, 888, 444, 444, 444, 444, 444, 444, 444,
	444, 444, 444, 444, 444, 444, 444, 444, 888, 888, 444, 444, 444, 444, 444, 444, 444, 444, 444, 444, 888, 444, 444,
	888, 888, 888, 444, 444, 444, 444, 444, 444, 444, 444, 888, 444, 444, 888, 444, 444, 444}

func TestSkyPowerIsTheTestedPulses(t *testing.T) {
	c, err := ParseCode("rc6-6-28", "0x0081A0C")
	if err != nil {
		t.Fatal(err)
	}
	f, err := c.Frame()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f, skyPower) {
		t.Errorf("pulses\n%v\nwant\n%v", f, skyPower)
	}
	s, err := c.Signal(5)
	if err != nil {
		t.Fatal(err)
	}
	if s.Carrier != 36000 || len(s.Frames) != 5 {
		t.Fatalf("carrier %d, %d frames", s.Carrier, len(s.Frames))
	}
	for i, fr := range s.Frames {
		want := 100 * time.Millisecond
		if i == 4 {
			want = 0
		}
		if fr.Gap != want || !slices.Equal(fr.Pulses, skyPower) {
			t.Errorf("frame %d: gap %v, pulses %v", i, fr.Gap, fr.Pulses)
		}
	}
}

// Encode, then decode, gives the code again, for every protocol.
func TestRoundTrip(t *testing.T) {
	values := map[string][]uint32{
		"rc6-0-16": {0, 0x040C, 0xFFFF, 0x8001},
		"rc6-6-20": {0, 0xFFFFF, 0x12345},
		"rc6-6-24": {0, 0xFFFFFF, 0x800F04},
		"rc6-6-28": {0x0081A0C, 0x0081ACC, 0x008163E, 0x0081600, 0xFFFFFFF, 0},
		"rc6-6-32": {0x800F040C, 0xFFFFFFFF, 0, 1},
		// The address bytes of necx are not inverse; the command bytes of
		// nec32 are not inverse: else they decode as nec or necx.
		"nec":     {0, 0x04F1, 0xFFFF},
		"necx":    {0x123456, 0xFE0000, 0x0000FF},
		"nec32":   {0x12345678, 0xFFFF0000, 0x00000001},
		"sirc-12": {0x010014, 0x010015, 0x1F007F, 0},
		"sirc-15": {0x970014, 0xFF007F},
		"sirc-20": {0x1A0B39, 0x1FFF7F, 0x000100},
	}
	for _, name := range Names() {
		vs := values[name]
		if len(vs) == 0 {
			t.Errorf("no values for %s", name)
		}
		p, err := ParseProtocol(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range vs {
			for _, toggle := range []bool{false, true} {
				if toggle && p.Family != RC6 {
					continue
				}
				c := Code{Protocol: p, Value: v, Toggle: toggle}
				f, err := c.Frame()
				if err != nil {
					t.Errorf("%v: %v", c, err)
					continue
				}
				if len(f)%2 != 1 {
					t.Errorf("%v: %d pulses, want an odd number", c, len(f))
				}
				got, ok := Decode(f)
				if !ok || got != c {
					t.Errorf("%v toggle %v: decoded %v toggle %v (ok %v)", c, toggle, got, got.Toggle, ok)
				}
			}
		}
	}
}

// A received frame has noise: marks are longer and spaces shorter than
// sent, as the MCE receiver gives them. The decoders still read it.
func TestDecodeWithNoise(t *testing.T) {
	for _, s := range []string{"rc6-6-28 0x0081A0C", "nec 0x04F1", "sirc-12 0x010014", "rc6-0-16 0x040C"} {
		proto, value, _ := strings.Cut(s, " ")
		c, err := ParseCode(proto, value)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := c.Frame()
		noisy := make([]uint32, len(f))
		for i, d := range f {
			if i%2 == 0 {
				noisy[i] = d + d/5
			} else {
				noisy[i] = d - d/5
			}
		}
		if got, ok := Decode(noisy); !ok || got.String() != s {
			t.Errorf("%s: decoded %v, %v", s, got, ok)
		}
	}
}

// The captures of Dan's Sky Stream remote (29 December 2026, mode2
// text from ir-ctl) decode to the codes in docs/av-control.md.
func TestCaptures(t *testing.T) {
	sky := func(cmd string) string { return "rc6-6-28 0x00816" + cmd }
	want := map[string]string{
		"captures/1.txt":           sky("01"),
		"captures/back.txt":        sky("83"),
		"captures/ok.txt":          sky("5C"),
		"captures/play-pause.txt":  sky("3E"),
		"captures/power.txt":       "rc6-6-28 0x0081A0C",
		"captures/power-again.txt": "rc6-6-28 0x0081A0C",
		"captures/up.txt":          sky("58"),
		"map/0-1.txt":              sky("00"),
		"map/1-1.txt":              sky("01"),
		"map/2-1.txt":              sky("02"),
		"map/3-1.txt":              sky("03"),
		"map/4-1.txt":              sky("04"),
		"map/5-1.txt":              sky("05"),
		"map/6-1.txt":              sky("06"),
		"map/7-1.txt":              sky("07"),
		"map/8-1.txt":              sky("08"),
		"map/9-1.txt":              sky("09"),
		"map/back-1.txt":           sky("83"),
		"map/colours-1.txt":        sky("2F"),
		"map/dots-1.txt":           sky("2C"),
		"map/home-1.txt":           "rc6-6-28 0x0081ACC",
		"map/mic-1.txt":            sky("2B"),
		"map/mic-2.txt":            sky("2B"),
		"map/ok-1.txt":             sky("5C"),
		"map/play-pause-1.txt":     sky("3E"),
		"map/plus-1.txt":           sky("30"),
		"map/power-1.txt":          "rc6-6-28 0x0081A0C",
		"map/power-2.txt":          "rc6-6-28 0x0081A0C",
		"map/ring-down-1.txt":      sky("59"),
		"map/ring-left-1.txt":      sky("5A"),
		"map/ring-right-1.txt":     sky("5B"),
		"map/ring-up-1.txt":        sky("58"),
		// Mute and volume send Sony TV codes: SIRC-12, device 1.
		"map/mute-1.txt":     "sirc-12 0x010014",
		"map/mute-2.txt":     "sirc-12 0x010014",
		"map/vol-up-1.txt":   "sirc-12 0x010012",
		"map/vol-up-2.txt":   "sirc-12 0x010012",
		"map/vol-down-1.txt": "sirc-12 0x010013",
		"map/vol-down-2.txt": "sirc-12 0x010013",
		// A held Power sends the Sony TV power code again and again.
		"map/power-hold.txt": "sirc-12 0x010015",
	}
	files, _ := filepath.Glob("testdata/*/*.txt")
	if len(files) != len(want) {
		t.Errorf("%d files in testdata, %d in the test", len(files), len(want))
	}
	for name, code := range want {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		d, err := ParseDurations(string(b))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		runs := Runs(Split(d))
		if len(runs) != 1 || !runs[0].Known || runs[0].Code.String() != code {
			t.Errorf("%s: %v, want %s", name, runs, code)
		}
	}
}

func TestSplit(t *testing.T) {
	got := Split([]int{-5000, +10, -20, +30, -9000, +40, -1, -2, +50, +60, -70, +80, -8000, -100000})
	want := [][]uint32{{10, 20, 30}, {40, 3, 50}, {60, 70, 80}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("frame %d: %v, want %v", i, got[i], want[i])
		}
	}
}

// A NEC press is the full frame, then repeat frames: one run.
func TestNECRepeat(t *testing.T) {
	c := Code{Protocol: Protocol{NEC, 0, 16}, Value: 0x04F1}
	s, err := c.Signal(3)
	if err != nil {
		t.Fatal(err)
	}
	var frames [][]uint32
	for i, f := range s.Frames {
		frames = append(frames, f.Pulses)
		if i == 0 && len(f.Pulses) != 67 || i > 0 && len(f.Pulses) != 3 {
			t.Errorf("frame %d: %d pulses", i, len(f.Pulses))
		}
		if i < 2 && Duration(f.Pulses)+f.Gap != 108*time.Millisecond {
			t.Errorf("frame %d: period %v", i, Duration(f.Pulses)+f.Gap)
		}
	}
	if r := Runs(frames); len(r) != 1 || r[0].String() != "nec 0x04F1 x3" {
		t.Errorf("runs %v", r)
	}
	if _, ok := Decode(necRepeat()); ok {
		t.Error("a repeat frame decoded as a code")
	}
}

func TestRunsOfUnknown(t *testing.T) {
	r := Runs([][]uint32{{100, 200, 300}, {100, 200, 300}, skyPower})
	if len(r) != 2 || r[0].String() != "raw +100 -200 +300 x2" || r[1].String() != "rc6-6-28 0x0081A0C x1" {
		t.Errorf("runs %v", r)
	}
}

func TestParseCodeErrors(t *testing.T) {
	for _, c := range []struct{ proto, value, want string }{
		{"rc6-6-29", "0x1", `ir: unknown protocol "rc6-6-29"; expected one of rc6-0-16, rc6-6-20, rc6-6-24, rc6-6-28, rc6-6-32, nec, necx, nec32, sirc-12, sirc-15, sirc-20`},
		{"rc6-6-28", "power", `ir: "power" is not a number such as 0x0081A0C`},
		{"rc6-6-28", "0x10000000", "ir: 0x10000000 does not fit rc6-6-28"},
		{"nec", "0x10000", "ir: 0x10000 does not fit nec"},
		{"sirc-12", "0x200000", "ir: 0x200000 does not fit sirc-12"},
		{"sirc-12", "0x80", "ir: 0x80 does not fit sirc-12"},
	} {
		_, err := ParseCode(c.proto, c.value)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s %s: %v, want %s", c.proto, c.value, err, c.want)
		}
	}
	if c, err := ParseCode("sirc-12", "65556"); err != nil || c.String() != "sirc-12 0x010014" {
		t.Errorf("decimal: %v %v", c, err)
	}
}

func TestParseRaw(t *testing.T) {
	for _, s := range []string{"2664 888 444", "+2664 -888 +444", "+2664, -888, 444"} {
		p, err := ParseRaw(s)
		if err != nil || !slices.Equal(p, []uint32{2664, 888, 444}) {
			t.Errorf("%q: %v %v", s, p, err)
		}
	}
	for s, want := range map[string]string{
		"":                `ir: a raw code needs marks and spaces in µs, such as "+2664 -888 +444"`,
		"2664 888":        "ir: a raw code must end with a mark: give an odd number of values",
		"-2664 888 444":   `ir: value 1 ("-2664") must start with +: marks and spaces alternate from a mark`,
		"2664 x 444":      `ir: "x" is not a duration from 1 to 500000 µs`,
		"2664 0 444":      `ir: "0" is not a duration from 1 to 500000 µs`,
		"2664 900000 444": `ir: "900000" is not a duration from 1 to 500000 µs`,
	} {
		if _, err := ParseRaw(s); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", s, err, want)
		}
	}
	if s := FormatRaw([]uint32{2664, 888, 444}); s != "+2664 -888 +444" {
		t.Errorf("format %q", s)
	}
}

func TestParsePronto(t *testing.T) {
	p, err := ParsePronto("0000 006D 0001 0001 0010 0020 0030 0040")
	if err != nil {
		t.Fatal(err)
	}
	if p.Carrier != 38029 {
		t.Errorf("carrier %d", p.Carrier)
	}
	if !slices.Equal(p.Once.Pulses, []uint32{421}) || p.Once.Gap != 841*time.Microsecond {
		t.Errorf("once %+v", p.Once)
	}
	if !slices.Equal(p.Repeat.Pulses, []uint32{1262}) || p.Repeat.Gap != 1683*time.Microsecond {
		t.Errorf("repeat %+v", p.Repeat)
	}
	s := p.Signal(3)
	if len(s.Frames) != 3 || s.Frames[0].Pulses[0] != 421 || s.Frames[2].Pulses[0] != 1262 || s.Frames[2].Gap != 0 {
		t.Errorf("signal %+v", s)
	}
	for in, want := range map[string]string{
		"0000 006D":                     `ir: Pronto hex needs at least 4 words, such as "0000 006D 0000 0001 ..."`,
		"0100 006D 0001 0000 0010 0020": "ir: Pronto format 0100 is not known; only 0000 (learned) is",
		"0000 006D 0002 0000 0010 0020": "ir: Pronto hex has 6 words; 2 once and 0 repeat pairs need 8",
		"0000 006D 0001 0000 0010 XYZW": `ir: Pronto word 6 ("XYZW") is not 4 hex digits`,
		"0000 0000 0001 0000 0010 0020": "ir: Pronto carrier word is 0",
		"0000 006D 0000 0000":           "ir: Pronto hex has no pairs",
	} {
		if _, err := ParsePronto(in); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", in, err, want)
		}
	}
}

// A learned Pronto code of the Sky puck's Power decodes as the code.
func TestProntoOfAnEncodedCode(t *testing.T) {
	// The carrier word 0x0073 is 36 kHz. The last pair ends with a space.
	words := []string{"0000", "0073", "001E", "0000"}
	pulses := append(slices.Clone(skyPower), 2664)
	for _, d := range pulses {
		n := int(float64(d)/(0x73*prontoUnit) + 0.5)
		words = append(words, hex4(n))
	}
	p, err := ParsePronto(strings.Join(words, " "))
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := Decode(p.Once.Pulses); !ok || c.String() != "rc6-6-28 0x0081A0C" {
		t.Errorf("decoded %v %v", c, ok)
	}
}

func hex4(n int) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[n>>12&15], digits[n>>8&15], digits[n>>4&15], digits[n&15]})
}
