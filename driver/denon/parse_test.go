package denon

import "testing"

// The lines of docs/av-control.md, "Telnet protocol (tested)".
func TestParse(t *testing.T) {
	for _, c := range []struct {
		line string
		want Message
	}{
		{"PWON", Power{On: true}},
		{"PWSTANDBY", Power{On: false}},
		{"ZMON", MainZone{On: true}},
		{"ZMOFF", MainZone{On: false}},
		{"SIAUX2", Input{Code: "AUX2"}},
		{"SISAT/CBL", Input{Code: "SAT/CBL"}},
		{"SVOFF", Other{Line: "SVOFF"}},
		{"MV255", Volume{Level: 25.5}},
		{"MV50", Volume{Level: 50}},
		{"MV05", Volume{Level: 5}},
		{"MVMAX 98", VolumeMax{Level: 98}},
		{"MVMAX 985", VolumeMax{Level: 98.5}},
		{"MVUP", Other{Line: "MVUP"}},
		{"MUOFF", Mute{On: false}},
		{"MUON", Mute{On: true}},
		{"MSSTEREO", SoundMode{Mode: "STEREO"}},
		{"MSDOLBY SURROUND", SoundMode{Mode: "DOLBY SURROUND"}},
		{"PSDRC AUTO", Other{Line: "PSDRC AUTO"}},
		{"MSQUICK1", Other{Line: "MSQUICK1"}},
		{"MSQUICK0", Other{Line: "MSQUICK0"}},
		{"MSSMART2", Other{Line: "MSSMART2"}},
		{"SSFUNSAT/CBL Sky", InputName{Code: "SAT/CBL", Name: "Sky"}},
		{"SSFUNMPLAY Google TV", InputName{Code: "MPLAY", Name: "Google TV"}},
		{"SSFUNAUX2 PC          ", InputName{Code: "AUX2", Name: "PC"}},
		{"SSFUN END", Other{Line: "SSFUN END"}},
		{"SSSODIRADIO USE", InputUse{Code: "IRADIO", Used: true}},
		{"SSSODUSB/IPOD DEL", InputUse{Code: "USB/IPOD", Used: false}},
		{"SSSOD END", Other{Line: "SSSOD END"}},
		{"SSINFFRMAVR 3700-4058-3040", Other{Line: "SSINFFRMAVR 3700-4058-3040"}},
		{"SI", Other{Line: "SI"}},
	} {
		if got := Parse(c.line); got != c.want {
			t.Errorf("%q: %#v, want %#v", c.line, got, c.want)
		}
	}
}

func TestFormatLevel(t *testing.T) {
	for _, c := range []struct {
		level float64
		want  string
	}{{45, "45"}, {45.5, "455"}, {5, "05"}, {0.5, "005"}, {0, "00"}, {98, "98"}, {120, "98"}, {-3, "00"}, {45.3, "455"}, {45.2, "45"}} {
		if got := FormatLevel(c.level); got != c.want {
			t.Errorf("%v: %q, want %q", c.level, got, c.want)
		}
		if l, ok := ParseLevel(FormatLevel(c.level)); !ok || FormatLevel(l) != c.want {
			t.Errorf("%v: no round trip", c.level)
		}
	}
	for _, bad := range []string{"", "1234", "-5", "+5", "UP", "4a"} {
		if _, ok := ParseLevel(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}
