package render

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The native preset does not use the accent of a key, and the colours
// preset with no accent draws as native: byte for byte.
func TestNativeIgnoresTheAccent(t *testing.T) {
	m := measurer(t)
	for _, tone := range []string{"idle", "active", "on", "live", "alert", "dim", theme.RunningTone} {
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
	for _, tone := range []string{"idle", theme.RunningTone} {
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

// Night draws the "on" key with amber corners and words on the idle
// background. The tone style, the fill style and the other tones do not
// change.
func TestOnStyles(t *testing.T) {
	m := measurer(t)
	night := withColors(theme.Colors{Preset: "night"})
	on := view.Face{Label: "Camera", Sub: "Ready", Tone: "on"}
	got := Renderer{M: m, Layout: night}.Face(on, 120)
	for _, want := range []string{`<path d="M`, `stroke="#F0962E" stroke-width="5" stroke-linejoin="round"/>`,
		`fill="#F0962E">CAMERA<`, `fill="#F0962E">READY<`, `rx="12" fill="#0A0A0B"/>`} {
		if !strings.Contains(got, want) {
			t.Errorf("corners: no %s: %s", want, got)
		}
	}
	tone := night
	tone.SetOnStyle(theme.OnTone)
	if got := (Renderer{M: m, Layout: tone}).Face(on, 120); !strings.Contains(got, `fill="none" stroke="#B98A52" stroke-width="5"/>`) {
		t.Errorf("tone: %s", got)
	}
	fill := night
	fill.SetLiveStyle(theme.LiveFill)
	if got := (Renderer{M: m, Layout: fill}).Face(on, 120); strings.Contains(got, `stroke-linejoin="round"/>`) {
		t.Errorf("fill style draws corners: %s", got)
	}
	native := theme.Defaults()
	native.SetLiveStyle(theme.LiveOutline)
	if got := (Renderer{M: m, Layout: native}).Face(on, 120); strings.Contains(got, `stroke-linejoin="round"/>`) {
		t.Errorf("native draws corners: %s", got)
	}
	for _, tone := range []string{"active", "idle", "dim"} {
		f := view.Face{Label: "Camera", Sub: "Live", Tone: tone}
		if strings.Contains(Renderer{M: m, Layout: night}.Face(f, 120), `stroke-linejoin="round"/>`) {
			t.Errorf("%s draws corners", tone)
		}
	}
}
