package render

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The native preset does not use the accent of a key, and the colours
// preset with no accent draws as native: byte for byte.
func TestNativeIgnoresTheAccent(t *testing.T) {
	m := measurer(t)
	for _, tone := range []string{"idle", "active", "on", "live", "alert", "dim", "pending"} {
		face := view.Face{Label: "Sky", Sub: "Live", Tone: tone}
		plain := Renderer{M: m}.Face(face, 120)
		colours := Renderer{M: m, Layout: withColors(theme.Colors{Preset: "colours"})}.Face(face, 120)
		face.Accent = "#4DA3FF"
		if got := (Renderer{M: m}).Face(face, 120); got != plain {
			t.Errorf("%s: native draws the accent: %s", tone, got)
		}
		if colours != plain {
			t.Errorf("%s: colours with no accent: %s", tone, colours)
		}
	}
}

// The outline style draws a lit key dark, with a line along its edge
// and its words in the colour of its tone. Other tones keep their fill.
func TestOutlineStyle(t *testing.T) {
	m := measurer(t)
	l := theme.Defaults()
	l.SetLiveStyle(theme.LiveOutline)
	r := Renderer{M: m, Layout: l}
	got := r.Face(view.Face{Label: "Speakers", Sub: "Active", Tone: "active"}, 120)
	bg := theme.Mix("#26282C", "#2BD46A", theme.OutlineTint)
	for _, want := range []string{`rx="12" fill="` + bg + `"/>`, `fill="none" stroke="#2BD46A" stroke-width="5"/>`, `fill="#2BD46A">SPEAKERS<`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s: %s", want, got)
		}
	}
	idle := r.Face(view.Face{Label: "Next", Tone: "idle"}, 120)
	if idle != (Renderer{M: m}).Face(view.Face{Label: "Next", Tone: "idle"}, 120) {
		t.Errorf("idle changed: %s", idle)
	}
}

// Night is outlined by default; its lit key is amber on near-black.
func TestNightPreset(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m, Layout: withColors(theme.Colors{Preset: "night"})}
	got := r.Face(view.Face{Label: "Speakers", Sub: "Active", Tone: "active"}, 120)
	if !strings.Contains(got, `stroke="#F0962E"`) || !strings.Contains(got, `fill="#F0962E">ACTIVE<`) {
		t.Errorf("active: %s", got)
	}
	level := r.Panel(view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "Volume", Value: 40, HasValue: true}})
	if !strings.Contains(level, `fill="#030303"`) || !strings.Contains(level, `fill="#C9661F"`) {
		t.Errorf("level: %s", level)
	}
}

// In the colours preset, a lit key fills with its accent, a key that is
// on shows a bar of it and the icon and the word in it, an idle key
// shows its icon in it, and a faded key tints its icon.
func TestColoursPresetAccent(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m, Layout: withColors(theme.Colors{Preset: "colours"})}
	icon, _ := theme.IconOf("speaker")
	const blue = "#4DA3FF"
	live := r.Face(view.Face{Icon: &icon, Label: "Sky", Sub: "Live", Tone: "active", Accent: blue}, 120)
	if ink, _ := theme.InkOf(blue); !strings.Contains(live, `rx="12" fill="`+blue+`"/>`) || !strings.Contains(live, `fill="`+ink+`">SKY<`) {
		t.Errorf("live: %s", live)
	}
	for _, tone := range []string{"on", "live"} {
		on := r.Face(view.Face{Icon: &icon, Label: "Sky", Sub: "On", Tone: tone, Accent: blue}, 120)
		if !strings.Contains(on, `<g clip-path="url(#bar)"><rect width="120" height="5" fill="`+blue+`"/></g>`) ||
			!strings.Contains(on, `rx="12" fill="#26282C"/>`) || !strings.Contains(on, `fill="`+blue+`">ON<`) ||
			!strings.Contains(on, `stroke="`+blue+`"`) {
			t.Errorf("%s: %s", tone, on)
		}
	}
	for _, tone := range []string{"idle", "pending"} {
		plain := r.Face(view.Face{Icon: &icon, Label: "Sky", Sub: "Ready", Tone: tone}, 120)
		idle := r.Face(view.Face{Icon: &icon, Label: "Sky", Sub: "Ready", Tone: tone, Accent: blue}, 120)
		if !strings.Contains(idle, `stroke="`+blue+`"`) || strings.Contains(idle, `fill="`+blue+`"`) ||
			strings.Contains(idle, `url(#bar)`) || strings.Replace(idle, blue, "#E9EAEC", -1) != plain {
			t.Errorf("%s: %s", tone, idle)
		}
	}
	dim := r.Face(view.Face{Icon: &icon, Label: "Sky", Sub: "Asleep", Tone: "dim", Accent: blue}, 120)
	if !strings.Contains(dim, `stroke="`+theme.Mix("#1B1C1F", blue, theme.AccentTintMix)+`"`) {
		t.Errorf("dim: %s", dim)
	}
}

// An on style with a pattern draws the "on" key of the outline style on
// the idle background, with the pattern in the colour of "active". The
// default style, the fill style and the other tones do not change.
func TestOnStyles(t *testing.T) {
	m := measurer(t)
	night := withColors(theme.Colors{Preset: "night"})
	on := view.Face{Label: "Camera", Sub: "Ready", Tone: "on"}
	plain := Renderer{M: m, Layout: night}.Face(on, 120)
	withStyle := func(l theme.Layout, style, ink string) Renderer {
		l.Key.OnStyle, l.Key.OnInk = style, ink
		return Renderer{M: m, Layout: l}
	}
	if got := withStyle(night, theme.OnTone, "").Face(on, 120); got != plain {
		t.Errorf("tone changed: %s", got)
	}
	native := Renderer{M: m}.Face(on, 120)
	if got := withStyle(theme.Defaults(), theme.OnDashed, "").Face(on, 120); got != native {
		t.Errorf("fill style changed: %s", got)
	}
	for _, tone := range []string{"active", "idle", "dim"} {
		f := view.Face{Label: "Camera", Sub: "Live", Tone: tone}
		if got := withStyle(night, theme.OnDashed, "").Face(f, 120); got != (Renderer{M: m, Layout: night}).Face(f, 120) {
			t.Errorf("%s changed: %s", tone, got)
		}
	}
	marks := map[string]string{
		theme.OnDashed: `<path d="M`, theme.OnDotted: `<circle `, theme.OnCorners: `<path d="M`, theme.OnHatch: `<g clip-path="url(#hatch)">`,
	}
	for _, style := range theme.OnStyles()[1:] {
		got := withStyle(night, style, "").Face(on, 120)
		for _, want := range []string{marks[style], `fill="#F0962E">CAMERA<`, `rx="12" fill="#0A0A0B"/>`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %s: %s", style, want, got)
			}
		}
		if strings.Contains(got, `stroke="#B98A52"`) || strings.Contains(got, `stroke-width="5"/>`) {
			t.Errorf("%s: an outline: %s", style, got)
		}
		quiet := withStyle(night, style, theme.OnInkIdle).Face(on, 120)
		if !strings.Contains(quiet, `fill="#A5A8AE">CAMERA<`) || !strings.Contains(quiet, marks[style]) {
			t.Errorf("%s idle ink: %s", style, quiet)
		}
	}
}
