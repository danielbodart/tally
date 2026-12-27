package render

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

func TestEditorPanelsDoNotFollowTheLayout(t *testing.T) {
	m := measurer(t)
	w := view.Panel{Kind: view.PanelWheel, Wheel: view.Wheel{Caption: "Keys", Index: 1, Count: 3, Prev: "Zoom", Cur: "Label size", Next: "Min label", CurDot: true}}
	v := view.Panel{Kind: view.PanelValue, Value: view.Value{Caption: "Label size", Value: "18px", Was: "was 17px", HasBar: true, Fraction: 0.3, Base: 0.28, Hint: "press: reset", Range: "8px – 40px"}}
	for _, p := range []view.Panel{w, v} {
		if (Renderer{M: m}).Panel(p) != (Renderer{M: m, Layout: bigger()}).Panel(p) {
			t.Errorf("panel %v follows the layout", p.Kind)
		}
	}
	got := Renderer{M: m}.Panel(w)
	for _, want := range []string{">KEYS<", ">2/3<", ">Label size<", ">Zoom<", ">Min label<", `<circle`, theme.LCD.Right} {
		if !strings.Contains(got, want) {
			t.Errorf("wheel has no %s: %s", want, got)
		}
	}
}

func TestValuePanelRefusalAndNix(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m}
	v := view.Value{Caption: "Big value", Value: "60px", HasBar: true, Fraction: 1, Hint: "press: reset", Range: "8px – 60px"}
	plain := r.Panel(view.Panel{Kind: view.PanelValue, Value: v})
	if !strings.Contains(plain, ">press: reset<") || strings.Contains(plain, ">NIX<") {
		t.Errorf("plain: %s", plain)
	}
	v.Refusal, v.Nix = "level: text hits bar", true
	got := r.Panel(view.Panel{Kind: view.PanelValue, Value: v})
	if !strings.Contains(got, `fill="`+theme.Warn+`">level: text hits bar<`) || strings.Contains(got, ">press: reset<") || !strings.Contains(got, ">NIX<") {
		t.Errorf("refusal: %s", got)
	}
}

func TestTestPatternShowsThePaddings(t *testing.T) {
	m := measurer(t)
	l := theme.Defaults()
	l.Panel.PadTop = 10
	got := Renderer{M: m, Layout: l}.Panel(view.Panel{Kind: view.PanelTestPattern})
	if !strings.Contains(got, `x="14.5" y="10.5" width="171" height="75"`) {
		t.Errorf("no level box: %s", got)
	}
	if !strings.Contains(got, `x="14.5" y="14.5" width="171" height="71" fill="none" stroke="`+theme.LCD.Left) {
		t.Errorf("no now-playing box: %s", got)
	}
}
