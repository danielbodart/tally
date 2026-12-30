package render

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

func withColors(c theme.Colors) theme.Layout {
	l := theme.Defaults()
	l.Colors = c
	return l
}

// A main colour changes the faces and panels that use it, with its ink.
func TestColoursChangeFacesAndPanels(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m, Layout: withColors(theme.Colors{Active: "#14C8B4", Level: "#22B8E6", Warn: "#FF7A1A"})}
	face := view.Face{Label: "Speakers", Sub: "Active", Tone: "active"}
	got := r.Face(face, 120)
	ink, dark := theme.InkOf("#14C8B4")
	if !dark || !strings.Contains(got, `fill="#14C8B4"`) || !strings.Contains(got, `fill="`+ink+`"`) {
		t.Errorf("active face: %s", got)
	}
	if plain := (Renderer{M: m}).Face(face, 120); strings.Contains(plain, "#14C8B4") {
		t.Error("the design draws the colour")
	}
	level := r.Panel(view.Panel{Kind: view.PanelLevel, Level: view.Level{Label: "Volume", Value: 40, HasValue: true}})
	if !strings.Contains(level, `fill="#22B8E6"`) {
		t.Errorf("level: %s", level)
	}
	warn := r.Face(view.Face{Label: "Mic", Warn: true}, 120)
	if !strings.Contains(warn, `stroke="#FF7A1A"`) {
		t.Errorf("warn: %s", warn)
	}
}

func TestWheelChipsAndRefusal(t *testing.T) {
	m := measurer(t)
	w := view.Wheel{Caption: "Palette", Index: 3, Count: 20, Prev: "Light green", Cur: "Teal", Next: "Cyan",
		PrevChip: "#4BE08A", CurChip: "#14C8B4", NextChip: "#1B1C1F"}
	got := Renderer{M: m}.Panel(view.Panel{Kind: view.PanelWheel, Wheel: w})
	for _, want := range []string{`width="10" height="10" rx="2" fill="#4BE08A"/>`, `width="16" height="16" rx="2" fill="#14C8B4"/>`,
		`fill="#1B1C1F" stroke="`, `x="36" y="72"`, ">Cyan<"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s: %s", want, got)
		}
	}
	w.Refusal = "turn dial 4 to tune"
	got = Renderer{M: m}.Panel(view.Panel{Kind: view.PanelWheel, Wheel: w})
	if strings.Contains(got, ">Cyan<") || !strings.Contains(got, `fill="`+theme.Warn+`">turn dial 4 to tune<`) {
		t.Errorf("refusal: %s", got)
	}
}

func TestTunePanel(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m}
	got := r.Panel(view.Panel{Kind: view.PanelTune, Tune: view.Tune{Color: "active", H: 142, S: 66, L: 50, Channel: 2}})
	for _, want := range []string{`<linearGradient id="tune-h"`, `fill="url(#tune-s)"`, ">INK DARK<", ">142°<", ">66%<", ">50%<",
		`fill="` + theme.LCD().Right + `">L<`, `fill="#2BD46A"`, ":1<"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s: %s", want, got)
		}
	}
	// A dark tone has light ink; a strip colour shows its hex, and Nix
	// takes the place of the tag.
	if got := r.Panel(view.Panel{Kind: view.PanelTune, Tune: view.Tune{Color: "alert"}}); !strings.Contains(got, ">INK LIGHT<") {
		t.Errorf("alert: %s", got)
	}
	strip := r.Panel(view.Panel{Kind: view.PanelTune, Tune: view.Tune{Color: "left"}})
	if !strings.Contains(strip, ">#4DA3FF<") || strings.Contains(strip, ">INK") {
		t.Errorf("left: %s", strip)
	}
	nix := r.Panel(view.Panel{Kind: view.PanelTune, Tune: view.Tune{Color: "left", Nix: true}})
	if !strings.Contains(nix, ">NIX<") || strings.Contains(nix, ">#4DA3FF<") {
		t.Errorf("nix: %s", nix)
	}
	// Every colour draws, and the tune panel does not follow the layout's
	// sizes.
	for _, f := range theme.ColorFields() {
		p := view.Panel{Kind: view.PanelTune, Tune: view.Tune{Color: f.Name, H: 10, S: 20, L: 30}}
		if r.Panel(p) != (Renderer{M: m, Layout: bigger()}).Panel(p) {
			t.Errorf("%s follows the layout", f.Name)
		}
	}
}

// A face's sub colour paints the state word only, over the colour of the
// tone. A failure keeps its own colour.
func TestSubColour(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m}
	live := view.Face{Icon: icon("sky"), Sub: "Live", Tone: "live"}
	plain := r.Face(live, 120)
	live.SubColor = "#123456"
	got := r.Face(live, 120)
	if strings.Count(got, "#123456") != 1 || plain == got {
		t.Errorf("live face with a sub colour: %s", got)
	}
	live.Warn = true
	if warn := r.Face(live, 120); strings.Contains(warn, "#123456") {
		t.Errorf("a failure takes the sub colour: %s", warn)
	}
}
