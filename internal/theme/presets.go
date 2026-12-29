package theme

// A preset is a named look: the colours of every key tone and of the
// strip, the live style of the lit tones, and what the accent colour of
// a key does. The main colours of Colors and the live style of
// KeyLayout apply on top of the preset. The presets are fixed data: a
// config picks one by name, and cannot add one.

// The live styles of the lit tones.
const (
	// LiveFill fills the key with the colour of its tone.
	LiveFill = "fill"
	// LiveOutline draws a dark key with a line along its edge and its
	// words in the colour of its tone.
	LiveOutline = "outline"
)

// LiveStyles gives the live styles in their fixed order.
func LiveStyles() []string { return []string{LiveFill, LiveOutline} }

// The on styles: how a key in the "on" tone shows in the outline live
// style. They are an experiment, so Dan can compare them on the deck.
// OnTone is the default and keeps the colours of the tone. The other
// styles draw a pattern along the edge in the colour of the "active"
// tone, so that "on" has the full colour but does not look like a lit
// key.
const (
	// OnTone: the key is outlined in the colour of the "on" tone.
	OnTone = "tone"
	// OnDashed: dashes along the edge.
	OnDashed = "dashed"
	// OnDotted: dots along the edge.
	OnDotted = "dotted"
	// OnCorners: an L-shaped bracket at each corner.
	OnCorners = "corners"
	// OnHatch: a band of diagonal stripes along the top edge.
	OnHatch = "hatch"
)

// OnStyles gives the on styles in their fixed order.
func OnStyles() []string { return []string{OnTone, OnDashed, OnDotted, OnCorners, OnHatch} }

// The inks of a key in an on style with a pattern.
const (
	// OnInkLit: the icon and the words have the colour of the pattern.
	OnInkLit = "lit"
	// OnInkIdle: the icon and the words have the colours of the idle
	// key. Only the pattern has the colour.
	OnInkIdle = "idle"
)

// OnInks gives the inks of an on style in their fixed order.
func OnInks() []string { return []string{OnInkLit, OnInkIdle} }

// litTones are the tones that fill a key with their colour in the fill
// style. In the outline style, they draw a line and words in it.
var litTones = []string{"active", "on", "alert", "bluetooth"}

// Lit tells that a tone fills the key in the fill style.
func Lit(tone string) bool {
	for _, t := range litTones {
		if t == tone {
			return true
		}
	}
	return false
}

// OutlineTint is how much of the tone's colour the background of an
// outlined key takes, over the idle background.
const OutlineTint = 0.08

// AccentUse tells what the accent colour of a key does in a tone.
type AccentUse int

const (
	// AccentNone: the tone keeps its own colours.
	AccentNone AccentUse = iota
	// AccentFill: the accent is the colour of the tone, with its ink.
	AccentFill
	// AccentBar: the key is the idle key with the icon and the state
	// word in the accent, and a bar of the accent along its top edge.
	AccentBar
	// AccentTint: the icon takes the accent, faded into the background.
	AccentTint
	// AccentIcon: the icon takes the accent. The tone keeps its other
	// colours.
	AccentIcon
)

// Main tells that the accent is the main colour of the tone: the fill,
// or the bar and the state word.
func (u AccentUse) Main() bool { return u == AccentFill || u == AccentBar }

// AccentTintMix is how much of the accent a tinted icon takes, over the
// background.
const AccentTintMix = 0.55

// NowTokens are the colours of the now-playing panel: the faint words
// (NO PLAYER) and the progress bar while it plays.
type NowTokens struct{ Dim, Fill string }

// BatteryTokens are the colours of a low battery. The mark and the
// percent show in Low or Critical on a dark Plate, so they read on any
// tone.
type BatteryTokens struct{ Low, Critical, Plate string }

// Preset is one named look.
type Preset struct {
	// Name is the name in the config; Label is the name that the
	// configuration mode shows.
	Name, Label string
	// LCD, Now, Warn and Battery are the colours of the strip and the
	// marks. OnImage is the tone of a key on a picture.
	LCD     LCDTokens
	Now     NowTokens
	Warn    string
	Battery BatteryTokens
	OnImage Tone
	// Live is the live style of the lit tones: LiveFill or LiveOutline.
	Live   string
	tones  map[string]Tone
	accent map[string]AccentUse
}

// Tone gives the colours of a tone in the preset, also of a tone that
// only tally sets. ok is false for an unknown name.
func (p Preset) Tone(name string) (Tone, bool) {
	t, ok := p.tones[name]
	return t, ok
}

// Accent tells what the accent colour of a key does in a tone.
func (p Preset) Accent(tone string) AccentUse { return p.accent[tone] }

// nativeTones are the tones of the design: the config's tones and those
// that only tally sets.
func nativeTones() map[string]Tone {
	out := make(map[string]Tone, len(tones)+len(faceTones))
	for n, t := range tones {
		out[n] = t
	}
	for n, t := range faceTones {
		out[n] = t
	}
	return out
}

// native is the look of the design: filled tone keys.
func native() Preset {
	return Preset{
		Name: "native", Label: "Native",
		LCD: LCD, Now: Now, Warn: Warn, Battery: Battery, OnImage: OnImage,
		Live: LiveFill, tones: nativeTones(),
	}
}

// night is the look for a dark room: near-black keys, no fills, warm
// colours only. A lit key is a line and words in its colour.
func night() Preset {
	const (
		base  = "#0A0A0B"
		amber = "#F0962E"
		sand  = "#B98A52"
		gold  = "#E0A15C"
		red   = "#FF5A4A"
		rust  = "#C9661F"
	)
	idle := Tone{BG: base, Icon: "#8A8C92", Label: "#A5A8AE", Sub: "#6A6D73"}
	withSub := func(t Tone, sub string) Tone { t.Sub = sub; return t }
	return Preset{
		Name: "night", Label: "Night ink",
		LCD: LCDTokens{
			Width: LCD.Width, Height: LCD.Height, Segment: LCD.Segment,
			BG: "#030303", Separator: "#141416", Text: gold, Muted: "#8C7358", Track: "#1E1A16",
			Level: rust, Alert: red, Left: rust, Right: gold,
		},
		Now:     NowTokens{Dim: "#6B5A47", Fill: rust},
		Warn:    amber,
		Battery: BatteryTokens{Low: amber, Critical: red, Plate: "#0A0705"},
		OnImage: Tone{BG: "#000000", Icon: "#E8DCCB", Label: "#E8DCCB", Sub: "#B9A58C"},
		Live:    LiveOutline,
		tones: map[string]Tone{
			"idle":           idle,
			"active":         InkedTone("active", amber),
			"on":             InkedTone("on", sand),
			"live":           withSub(idle, gold),
			"alert":          InkedTone("alert", red),
			"dim":            {BG: base, Icon: "#4A4C51", Label: "#6A6D73", Sub: "#55585E"},
			"pending":        withSub(idle, amber),
			"bluetooth":      InkedTone("bluetooth", "#D9A066"),
			"bluetooth-idle": {BG: "#1A140C", Icon: "#C9A27A", Label: "#D9C6AE", Sub: "#A08060"},
		},
	}
}

// colours is the look of the design, with the accent colour of each
// key: a lit key fills with its accent, a key that is on shows a bar of
// it and its icon and word in it, an idle key shows its icon in it, and
// a faded key keeps a hint of it in its icon. A key with no accent
// keeps the colours of its tone.
func colours() Preset {
	p := native()
	p.Name, p.Label = "colours", "Colours"
	p.accent = map[string]AccentUse{
		"idle": AccentIcon, "pending": AccentIcon,
		"active": AccentFill, "on": AccentBar, "live": AccentBar, "dim": AccentTint,
	}
	return p
}

// presets is the order of the presets in error messages and in the
// configuration mode. The first is the default.
var presets = []Preset{native(), night(), colours()}

// PresetNames gives the preset names in their fixed order.
func PresetNames() []string {
	out := make([]string, len(presets))
	for i, p := range presets {
		out[i] = p.Name
	}
	return out
}

// PresetOf gives a preset by its name. "" is the default preset. ok is
// false for an unknown name.
func PresetOf(name string) (Preset, bool) {
	if name == "" {
		return presets[0], true
	}
	for _, p := range presets {
		if p.Name == name {
			return p, true
		}
	}
	return Preset{}, false
}
