package engine

import (
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/view"
)

// pagesConfig has a base with two keys and a dial, and a page "tv" that
// sets key 0 and dial 0. The page shows while the display is on.
const pagesConfig = `{
	"keys": [{"label": "A", "press": ["a"]}, {"label": "Open", "press": {"action": "page.show", "args": ["tv"]}},
		{"label": "Page", "status": {"source": "page"}, "states": {"tv": {"sub": "TV"}, "base": {"sub": "Base"}}}],
	"dials": [{"press": ["dial-base"], "panel": {"kind": "level", "label": "Base"}}],
	"pages": {"tv": {
		"when": {"source": "display", "state": "on"},
		"keys": [{"label": "Up", "press": ["up"]}, null, null, {"label": "Back", "press": {"action": "page.back"}}],
		"dials": [{"press": ["dial-tv"], "panel": {"kind": "level", "label": "TV"}}]
	}}
}`

func label(g *rig, i int) string {
	k, _ := g.s.key(i)
	return k.Face.Label
}

func TestPagesShowAndGoBack(t *testing.T) {
	g := newRig(t, pagesConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	if label(g, 0) != "A" || g.s.panel(0).Level.Label != "Base" {
		t.Fatalf("base: %q %q", label(g, 0), g.s.panel(0).Level.Label)
	}
	pressKey(g, 1)
	if label(g, 0) != "Up" || label(g, 1) != "Open" || label(g, 3) != "Back" || g.s.panel(0).Level.Label != "TV" {
		t.Fatalf("tv: %q %q %q %q", label(g, 0), label(g, 1), label(g, 3), g.s.panel(0).Level.Label)
	}
	if k, _ := g.s.key(2); k.Face.Sub != "TV" {
		t.Errorf("the page source: %q", k.Face.Sub)
	}
	pressKey(g, 0)
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.settle()
	if c := g.r.took(); !slices.Contains(c, "up") || !slices.Contains(c, "dial-tv") || slices.Contains(c, "a") {
		t.Errorf("calls %q", c)
	}
	pressKey(g, 3)
	if label(g, 0) != "A" || label(g, 3) != "" {
		t.Fatalf("after back: %q %q", label(g, 0), label(g, 3))
	}
	if k, _ := g.s.key(3); k.Kind != view.KeyBlank {
		t.Errorf("key 3 %+v", k)
	}
}

func TestPagesFollowASource(t *testing.T) {
	g := newRig(t, pagesConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	g.screen.set("on")
	g.settle()
	if label(g, 0) != "Up" {
		t.Fatalf("display on: %q", label(g, 0))
	}
	// page.back with no page.show goes to the page that the source gives.
	pressKey(g, 3)
	if label(g, 0) != "Up" {
		t.Fatalf("back on a followed page: %q", label(g, 0))
	}
	g.screen.set("off")
	g.settle()
	if label(g, 0) != "A" {
		t.Fatalf("display off: %q", label(g, 0))
	}
}

// The chord of the configuration mode works on a page.
func TestPagesKeepTheChord(t *testing.T) {
	g := newRig(t, pagesConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 1)
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 3})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 3})
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelWheel {
		t.Fatalf("panel %+v", p)
	}
	for _, c := range g.r.took() {
		if c == "dial-tv" {
			t.Error("the chord pressed the dial")
		}
	}
}
