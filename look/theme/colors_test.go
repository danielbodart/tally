package theme

import (
	"math"
	"strings"
	"testing"
)

// With the design's colours, every tone and strip colour is the
// design's, exactly.
func TestZeroColorsAreTheDesign(t *testing.T) {
	var c Colors
	for _, name := range append(ToneNames(), "bluetooth", "bluetooth-idle") {
		got, ok := c.Tone(name)
		want, _ := FaceToneOf(name)
		if !ok || got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	if c.LCD() != lcd {
		t.Errorf("lcd %+v", c.LCD())
	}
	if c.ProgressColor() != now.Fill || c.WarnColor() != Warn || c.BatteryLowColor() != battery.Low || c.BatteryCriticalColor() != battery.Critical {
		t.Error("other colours")
	}
	// The design's colour, set, is stored as none.
	for _, f := range ColorFields() {
		f.Set(&c, strings.ToLower(f.Default))
	}
	if c != (Colors{}) {
		t.Errorf("defaults stored: %+v", c)
	}
}

func TestColorFieldsHaveTheirDefaults(t *testing.T) {
	want := map[string]string{"idle": "#26282C", "active": "#2BD46A", "on": "#FFB000", "live": "#4BE08A", "alert": "#D61F26",
		"dim": "#1B1C1F", "running": "#F0962E", "bluetooth": "#4DA3FF", "bluetoothIdle": "#183A63", "level": "#2BD46A",
		"muted": "#D61F26", "left": "#4DA3FF", "right": "#FFB000", "progress": "#4DA3FF", "track": "#26282C", "warn": "#FFB000",
		"batteryLow": "#FFB000", "batteryCritical": "#FF5A5F"}
	if len(ColorFields()) != len(want) {
		t.Fatalf("%d fields", len(ColorFields()))
	}
	for _, f := range ColorFields() {
		if f.Default != want[f.Name] {
			t.Errorf("%s: %s", f.Name, f.Default)
		}
	}
}

func TestPalette(t *testing.T) {
	s := Swatches()
	if len(s) != 18 || s[0] != (Swatch{"Green", "#2BD46A"}) || s[17] != (Swatch{"Black", "#1B1C1F"}) {
		t.Errorf("swatches %v", s)
	}
	seen := map[string]bool{}
	for _, w := range s {
		if seen[w.Hex] || len(w.Hex) != 7 || strings.ToUpper(w.Hex) != w.Hex {
			t.Errorf("swatch %v", w)
		}
		seen[w.Hex] = true
	}
}

// HSL to hex and back gives the same colour.
func TestHSLRoundTrip(t *testing.T) {
	hexes := []string{"#000000", "#FFFFFF", "#808080"}
	for _, w := range Swatches() {
		hexes = append(hexes, w.Hex)
	}
	for v := 0; v < 1<<24; v += 9973 {
		hexes = append(hexes, hexOf(float64(v>>16)/255, float64(v>>8&255)/255, float64(v&255)/255))
	}
	for _, hex := range hexes {
		h, s, l := HSLOf(hex)
		if h < 0 || h >= 360 || s < 0 || s > 100.0000001 || l < 0 || l > 100 {
			t.Fatalf("%s: %v %v %v", hex, h, s, l)
		}
		if got := HexOfHSL(h, s, l); got != hex {
			t.Errorf("%s: %v %v %v gives %s", hex, h, s, l, got)
		}
	}
	// The hue wraps.
	if HexOfHSL(-30, 80, 50) != HexOfHSL(330, 80, 50) || HexOfHSL(390, 80, 50) != HexOfHSL(30, 80, 50) {
		t.Error("hue does not wrap")
	}
	if h, s, l := HSLOf("#FF0000"); h != 0 || s != 100 || l != 50 {
		t.Errorf("red %v %v %v", h, s, l)
	}
}

func TestContrast(t *testing.T) {
	if c := Contrast("#000000", "#FFFFFF"); math.Abs(c-21) > 1e-9 {
		t.Errorf("black on white %v", c)
	}
	if c := Contrast("#777777", "#777777"); c != 1 {
		t.Errorf("same %v", c)
	}
}

// The ink is dark on a light background and light on a dark one: the one
// with the higher contrast.
func TestInkChoice(t *testing.T) {
	for _, c := range []struct {
		bg   string
		dark bool
	}{
		{"#2BD46A", true}, {"#FFB000", true}, {"#F4F4F5", true}, {"#4DA3FF", true}, {"#14C8B4", true},
		{"#D61F26", false}, {"#183A63", false}, {"#26282C", false}, {"#1B1C1F", false}, {"#7A1FB0", false},
	} {
		ink, dark := InkOf(c.bg)
		if dark != c.dark {
			t.Errorf("%s: dark %v", c.bg, dark)
		}
		other := lightInk
		if !dark {
			other = darkInk(c.bg)
		}
		if Contrast(c.bg, ink) < Contrast(c.bg, other) {
			t.Errorf("%s: %s is not the better ink", c.bg, ink)
		}
	}
	// The dark ink is of the background's hue.
	if h, _, l := HSLOf(darkInk("#14C8B4")); math.Abs(h-174) > 3 || math.Round(l) != 6 {
		t.Errorf("dark ink of teal: %v %v", h, l)
	}
}

func TestCustomTones(t *testing.T) {
	c := Colors{Active: "#14C8B4", Idle: "#183A63", Live: "#FF7A1A"}
	a, _ := c.Tone("active")
	ink, _ := InkOf("#14C8B4")
	if a != (Tone{BG: "#14C8B4", Icon: ink, Label: ink, Sub: ink}) {
		t.Errorf("active %+v", a)
	}
	idle, _ := c.Tone("idle")
	if idle.BG != "#183A63" || idle.Label == idle.Sub || Contrast(idle.BG, idle.Label) < 4.5 {
		t.Errorf("idle %+v", idle)
	}
	// Live is the idle key with its own state word; running keeps its
	// word on the new idle key.
	live, _ := c.Tone("live")
	if live != (Tone{BG: idle.BG, Icon: idle.Icon, Label: idle.Label, Sub: "#FF7A1A"}) {
		t.Errorf("live %+v", live)
	}
	running, _ := c.Tone(RunningTone)
	if running.BG != "#183A63" || running.Sub != "#F0962E" {
		t.Errorf("running %+v", running)
	}
	// Other tones keep the design.
	on, _ := c.Tone("on")
	if want, _ := ToneOf("on"); on != want {
		t.Errorf("on %+v", on)
	}
	// Dim stays faint on its new background.
	d, _ := Colors{Dim: "#303236"}.Tone("dim")
	if Contrast(d.BG, d.Icon) > 3.5 || d.Icon == d.BG {
		t.Errorf("dim %+v", d)
	}
	if _, ok := c.Tone("nope"); ok {
		t.Error("unknown tone")
	}
}

func TestLCDColours(t *testing.T) {
	c := Colors{Level: "#22B8E6", Muted: "#FF7A1A", Left: "#A66BFF", Right: "#F2D930", Track: "#303236"}
	l := c.LCD()
	if l.Level != "#22B8E6" || l.Alert != "#FF7A1A" || l.Left != "#A66BFF" || l.Right != "#F2D930" || l.Track != "#303236" ||
		l.BG != lcd.BG || l.Text != lcd.Text || l.Width != lcd.Width {
		t.Errorf("lcd %+v", l)
	}
}

// Every preset has every tone. The native preset is the design.
func TestPresets(t *testing.T) {
	if got := strings.Join(PresetNames(), " "); got != "native night colours" {
		t.Errorf("names %s", got)
	}
	if p, _ := PresetOf(""); p.Name != "native" {
		t.Errorf("default %s", p.Name)
	}
	if _, ok := PresetOf("dark"); ok {
		t.Error("unknown preset")
	}
	for _, n := range PresetNames() {
		p, _ := PresetOf(n)
		for _, tone := range append(ToneNames(), "bluetooth", "bluetooth-idle") {
			if _, ok := p.Tone(tone); !ok {
				t.Errorf("%s: no tone %s", n, tone)
			}
		}
	}
	night := Colors{Preset: "night"}
	if night.LCD().BG != "#030303" || night.WarnColor() != "#F0962E" {
		t.Errorf("night lcd %+v", night.LCD())
	}
	if l := (Layout{Colors: night}); l.LiveStyle() != LiveOutline {
		t.Error("night is not outlined")
	}
	// A preset's colour, set, is stored as none.
	f, _ := ColorFieldOf("active")
	f.Set(&night, "#F0962E")
	if night.Active != "" || f.defaultOf(night) != "#F0962E" || f.Default != "#2BD46A" {
		t.Errorf("night active %+v", night)
	}
}

// Night has warm colours only: every coloured part of a tone and of the
// strip has a hue from red to amber. Greys are allowed.
func TestNightIsWarm(t *testing.T) {
	p, _ := PresetOf("night")
	var all []string
	for _, tone := range append(ToneNames(), "bluetooth", "bluetooth-idle") {
		t, _ := p.Tone(tone)
		all = append(all, t.BG, t.Icon, t.Label, t.Sub)
	}
	l := p.LCD
	all = append(all, l.BG, l.Separator, l.Text, l.Muted, l.Track, l.Level, l.Alert, l.Left, l.Right, p.Now.Dim, p.Now.Fill, p.Warn, p.Battery.Low, p.Battery.Critical)
	for _, c := range all {
		if h, s, _ := HSLOf(c); s > 12 && h > 50 && h < 345 {
			t.Errorf("%s is not warm: hue %.0f", c, h)
		}
	}
}
