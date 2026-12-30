package theme

import (
	"math"
	"strconv"
	"strings"
)

// Colors are the preset of the theme and the main colours that change
// it. An empty value keeps the colour of the preset. A value is
// "#RRGGBB" in capitals; Set keeps it so, and stores the preset's colour
// as "".
//
// A key tone has one main colour: its background, or for a tone that is
// the idle key with a coloured state word (live, running), that word.
// tally sets the ink (the icon, the label and the state word) of a
// background for the best contrast. With the preset's colour, the tone
// keeps the inks of the preset exactly.
type Colors struct {
	// Preset is the name of the preset, as in PresetNames(). "" is the
	// default preset, native: the config stores native as "".
	Preset string

	Idle, Active, On, Live, Alert, Dim, Running, Bluetooth, BluetoothIdle         string
	Level, Muted, Left, Right, Progress, Track, Warn, BatteryLow, BatteryCritical string
}

// Base gives the preset of the colours. An unknown name gives the
// default preset.
func (c Colors) Base() Preset {
	if p, ok := PresetOf(c.Preset); ok {
		return p
	}
	return presets[0]
}

// ColorRole tells what a main colour is.
type ColorRole int

const (
	// RoleBackground is the background of a key tone. tally sets its ink.
	RoleBackground ColorRole = iota
	// RoleAccent is the state word of a tone that is the idle key.
	RoleAccent
	// RoleStrip is a colour of the LCD strip, or a mark on a key.
	RoleStrip
)

// ColorField is one main colour of Colors.
type ColorField struct {
	// Name is the field in the config's theme.colors; Label is the name
	// that the configuration mode shows.
	Name, Label string
	// Tone is the tone of a key tone colour, else "".
	Tone string
	Role ColorRole
	// Default is the colour of the design: of the native preset.
	Default string
	field   func(*Colors) *string
	// base gives the colour in a preset.
	base func(Preset) string
	// follows is the field whose colour an empty value takes, or "".
	follows string
}

// defaultOf gives the colour of the preset of c: the colour that an
// empty value keeps.
func (f ColorField) defaultOf(c Colors) string {
	if f.follows != "" {
		return c.of(f.follows)
	}
	return f.base(c.Base())
}

// Get gives the stored value: "" for the design's colour.
func (f ColorField) Get(c *Colors) string { return *f.field(c) }

// Of gives the colour, "#RRGGBB".
func (f ColorField) Of(c Colors) string {
	if v := *f.field(&c); v != "" {
		return v
	}
	return f.defaultOf(c)
}

// Set changes the colour. It does not check it.
func (f ColorField) Set(c *Colors, hex string) {
	hex = strings.ToUpper(hex)
	if hex == f.defaultOf(*c) {
		hex = ""
	}
	*f.field(c) = hex
}

func toneField(name, label, tone string, role ColorRole, field func(*Colors) *string) ColorField {
	base := func(p Preset) string {
		t, _ := p.Tone(tone)
		if role == RoleAccent {
			return t.Sub
		}
		return t.BG
	}
	return ColorField{Name: name, Label: label, Tone: tone, Role: role, Default: base(native()), field: field, base: base}
}

func stripField(name, label string, base func(Preset) string, field func(*Colors) *string) ColorField {
	return ColorField{Name: name, Label: label, Role: RoleStrip, Default: base(native()), field: field, base: base}
}

// colorFields is the order of the colours in the config's error messages
// and in the configuration mode: the key tones, then the strip.
var colorFields = []ColorField{
	toneField("idle", "Idle", "idle", RoleBackground, func(c *Colors) *string { return &c.Idle }),
	toneField("active", "Active", "active", RoleBackground, func(c *Colors) *string { return &c.Active }),
	toneField("on", "On", "on", RoleBackground, func(c *Colors) *string { return &c.On }),
	toneField("live", "Live", "live", RoleAccent, func(c *Colors) *string { return &c.Live }),
	toneField("alert", "Alert", "alert", RoleBackground, func(c *Colors) *string { return &c.Alert }),
	toneField("dim", "Dim", "dim", RoleBackground, func(c *Colors) *string { return &c.Dim }),
	toneField("running", "Running", RunningTone, RoleAccent, func(c *Colors) *string { return &c.Running }),
	toneField("bluetooth", "Bluetooth", "bluetooth", RoleBackground, func(c *Colors) *string { return &c.Bluetooth }),
	toneField("bluetoothIdle", "Bluetooth idle", "bluetooth-idle", RoleBackground, func(c *Colors) *string { return &c.BluetoothIdle }),
	stripField("level", "Level", func(p Preset) string { return p.LCD.Level }, func(c *Colors) *string { return &c.Level }),
	stripField("muted", "Muted", func(p Preset) string { return p.LCD.Alert }, func(c *Colors) *string { return &c.Muted }),
	stripField("left", "Mix left", func(p Preset) string { return p.LCD.Left }, func(c *Colors) *string { return &c.Left }),
	stripField("right", "Mix right", func(p Preset) string { return p.LCD.Right }, func(c *Colors) *string { return &c.Right }),
	stripField("progress", "Progress", func(p Preset) string { return p.Now.Fill }, func(c *Colors) *string { return &c.Progress }),
	stripField("track", "Track", func(p Preset) string { return p.LCD.Track }, func(c *Colors) *string { return &c.Track }),
	{Name: "warn", Label: "Warning", Role: RoleStrip, Default: Amber, field: func(c *Colors) *string { return &c.Warn }, follows: RunningTone},
	stripField("batteryLow", "Battery low", func(p Preset) string { return p.Battery.Low }, func(c *Colors) *string { return &c.BatteryLow }),
	stripField("batteryCritical", "Battery critical", func(p Preset) string { return p.Battery.Critical }, func(c *Colors) *string { return &c.BatteryCritical }),
}

// ColorFields gives the main colours in their fixed order.
func ColorFields() []ColorField { return append([]ColorField(nil), colorFields...) }

// ColorFieldOf gives the main colour of a config name.
func ColorFieldOf(name string) (ColorField, bool) {
	for _, f := range colorFields {
		if f.Name == name {
			return f, true
		}
	}
	return ColorField{}, false
}

// Swatch is a named colour of the palette.
type Swatch struct{ Name, Hex string }

// swatches are the palette of the configuration mode, from the mockup.
var swatches = []Swatch{
	{"Green", "#2BD46A"}, {"Light green", "#4BE08A"}, {"Teal", "#14C8B4"}, {"Cyan", "#22B8E6"},
	{"Blue", "#4DA3FF"}, {"Navy", "#183A63"}, {"Indigo", "#6B7BFF"}, {"Violet", "#A66BFF"},
	{"Magenta", "#E04FB0"}, {"Red", "#D61F26"}, {"Coral", "#FF5A5F"}, {"Orange", "#FF7A1A"},
	{"Amber", "#FFB000"}, {"Yellow", "#F2D930"}, {"White", "#F4F4F5"}, {"Grey", "#A5A8AE"},
	{"Graphite", "#26282C"}, {"Black", "#1B1C1F"},
}

// Swatches gives the palette in its fixed order.
func Swatches() []Swatch { return append([]Swatch(nil), swatches...) }

// The ink of a background: how much of the ink each part of a tone
// takes, over the background. The design's idle key has a softer state
// word; its faded keys (dim) have faint ink. Other tones are solid.
type inkShape struct{ icon, label, sub float64 }

var shapes = map[string]inkShape{
	"idle":           {0.9, 0.95, 0.6},
	"bluetooth-idle": {0.9, 0.95, 0.6},
	"dim":            {0.3, 0.42, 0.3},
}

// Tone gives the colours of a tone with these main colours. ok is false
// for an unknown name.
func (c Colors) Tone(name string) (Tone, bool) {
	t, ok := c.Base().Tone(name)
	if !ok {
		return t, false
	}
	switch name {
	case "live", RunningTone:
		// The idle key, with its own state word.
		f, _ := ColorFieldOf(name)
		if c.Idle == "" && f.Get(&c) == "" {
			return t, true
		}
		idle, _ := c.Tone("idle")
		idle.Sub = f.Of(c)
		return idle, true
	}
	for _, f := range colorFields {
		if f.Tone == name {
			if v := f.Get(&c); v != "" {
				return InkedTone(name, v), true
			}
		}
	}
	return t, true
}

// InkedTone gives a tone on a background, with the ink of that
// background.
func InkedTone(name, bg string) Tone {
	ink, _ := InkOf(bg)
	s, ok := shapes[name]
	if !ok {
		s = inkShape{1, 1, 1}
	}
	return Tone{BG: bg, Icon: Mix(bg, ink, s.icon), Label: Mix(bg, ink, s.label), Sub: Mix(bg, ink, s.sub)}
}

// LCDTokens are the size and colours of the LCD strip.
type LCDTokens struct {
	Width, Height, Segment            int
	BG, Separator, Text, Muted, Track string
	Level, Alert, Left, Right         string
}

// LCD gives the strip's colours with these main colours.
func (c Colors) LCD() LCDTokens {
	l := c.Base().LCD
	l.Track = c.of("track")
	l.Level, l.Alert, l.Left, l.Right = c.of("level"), c.of("muted"), c.of("left"), c.of("right")
	return l
}

// ProgressColor is the colour of the now-playing bar while it plays.
func (c Colors) ProgressColor() string { return c.of("progress") }

// RunningColor is the one colour of all that runs: see RunningTone.
func (c Colors) RunningColor() string { return c.of("running") }

// WarnColor is the colour of the failure marks and of the ring of a hold: the
// colour of what runs, if the theme gives no other.
func (c Colors) WarnColor() string { return c.of("warn") }

// BatteryLowColor and BatteryCriticalColor are the low battery colours.
func (c Colors) BatteryLowColor() string      { return c.of("batteryLow") }
func (c Colors) BatteryCriticalColor() string { return c.of("batteryCritical") }

func (c Colors) of(name string) string {
	f, _ := ColorFieldOf(name)
	return f.Of(c)
}

// The colour maths: sRGB, HSL and the contrast of WCAG 2.

func rgbOf(hex string) (r, g, b float64) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return float64(v>>16&0xFF) / 255, float64(v>>8&0xFF) / 255, float64(v&0xFF) / 255
}

func hexOf(r, g, b float64) string {
	c := func(v float64) int { return int(math.Round(math.Max(0, math.Min(1, v)) * 255)) }
	s := strconv.FormatInt(int64(c(r)<<16|c(g)<<8|c(b)), 16)
	return "#" + strings.ToUpper(strings.Repeat("0", 6-len(s))+s)
}

// HSLOf gives the hue (0 to less than 360), the saturation and the
// lightness (0 to 100) of a colour.
func HSLOf(hex string) (h, s, l float64) {
	r, g, b := rgbOf(hex)
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l * 100
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h >= 360 {
		h -= 360
	}
	return h, s * 100, l * 100
}

// HexOfHSL gives the colour of a hue in degrees (any value: it wraps), a
// saturation and a lightness (0 to 100).
func HexOfHSL(h, s, l float64) string {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s, l = math.Max(0, math.Min(100, s))/100, math.Max(0, math.Min(100, l))/100
	if s == 0 {
		return hexOf(l, l, l)
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	k := h / 360
	part := func(t float64) float64 {
		if t < 0 {
			t++
		}
		if t > 1 {
			t--
		}
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return hexOf(part(k+1.0/3), part(k), part(k-1.0/3))
}

// Luminance is the relative luminance of a colour, as WCAG 2 defines it.
func Luminance(hex string) float64 {
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b := rgbOf(hex)
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// Contrast is the contrast ratio of two colours, from 1 to 21.
func Contrast(a, b string) float64 {
	la, lb := Luminance(a), Luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// lightInk is the light ink of a background.
const lightInk = "#FFFFFF"

// darkInk gives the dark ink of a background: a very dark colour of its
// hue, so it reads as one with it.
func darkInk(bg string) string {
	h, s, _ := HSLOf(bg)
	return HexOfHSL(h, math.Min(s, 60), 6)
}

// InkOf gives the ink of a background: the dark or the light ink,
// whichever has the higher contrast. dark tells which. A tie is dark.
func InkOf(bg string) (ink string, dark bool) {
	d := darkInk(bg)
	if Contrast(bg, d) >= Contrast(bg, lightInk) {
		return d, true
	}
	return lightInk, false
}

// Mix gives the colour f of the way from a to b, per channel in sRGB.
func Mix(a, b string, f float64) string {
	if f == 1 {
		return b
	}
	ar, ag, ab := rgbOf(a)
	br, bg, bb := rgbOf(b)
	return hexOf(ar+(br-ar)*f, ag+(bg-ag)*f, ab+(bb-ab)*f)
}
