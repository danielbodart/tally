package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/view"
)

// stripConfig has a key A, a controls dial, and the strip: two
// controls for A while A is live, and a fallback text.
const stripConfig = `{"keys": [{"id": "A", "status": ["s0"], "refresh": ["audio"], "states": {"live": {"sub": "LIVE"}}}],
	"dials": [{"id": "controls", "directions": {"left": "-", "right": "+"},
		"turn": {"action": "controls.next", "args": ["{direction}{step}"]}, "press": {"action": "controls.first"}}],
	"strip": {"change": "%s", "sources": {
		"a": {"label": "A", "when": {"source": {"source": "key", "args": ["A"]}, "state": "live"}, "controls": [
			{"name": "One", "blocks": [{"kind": "controls", "span": 2}, {"label": "Play", "press": ["play"]},
				{"label": "Fail", "press": ["fail"]}, {"kind": "choice", "span": 4, "status": ["mode"],
				"values": ["X", "Y", "Z", "W"], "press": ["mode", "{value}"]}]},
			{"name": "Two", "blocks": [{"kind": "controls", "span": 2}, {"kind": "cycle", "span": 2, "status": ["mode"],
				"values": ["X", "Y"], "press": ["mode", "{value}"]}]}]},
		"idle": {"controls": [{"name": "Idle", "blocks": [{"kind": "text", "span": 6, "caption": "Nothing live", "text": "Push"}]}]}}}}`

func newStripRig(t *testing.T, change string) (*rig, *outputs) {
	t.Helper()
	o := &outputs{m: map[string]string{"s0": "standby", "mode": "X"}}
	g := newRig(t, strings.Replace(stripConfig, "%s", change, 1), map[string]func([]string) command.Output{
		"fail": func([]string) command.Output { return command.Output{Code: 1} },
		"*":    o.answer,
	})
	g.e.Start()
	g.settle()
	return g, o
}

// controls gives the controls view over the strip, and checks that each
// part that shows the controls shows the same view. A part with no block
// over it shows the panel of its dial.
func (g *rig) controls(t *testing.T) view.Controls {
	t.Helper()
	p := g.s.panel(0)
	if p.Kind != view.PanelControls {
		t.Fatalf("the strip shows panel kind %v", p.Kind)
	}
	for i := 1; i < 4; i++ {
		q := g.s.panel(i)
		if q.Kind != view.PanelControls {
			continue
		}
		q.Controls.Part = 0
		if q.Controls != p.Controls {
			t.Fatalf("part %d differs", i)
		}
	}
	return p.Controls
}

func stripTap(x int) input.Event { return input.Event{Kind: input.StripTap, Index: x / 200, X: x} }

// The strip shows the controls of the source whose when holds, else the
// fallback. The controls dial moves through the controls of the source,
// and its press goes back to the first.
func TestControlsFollowTheirSource(t *testing.T) {
	g, o := newStripRig(t, "none")
	if c := g.controls(t); c.Row.Blocks[0].Kind != view.BlockText || c.Row.Blocks[0].Caption != "Nothing live" {
		t.Fatalf("A asleep: %+v", c.Row.Blocks[0])
	}
	o.set("s0", "live")
	g.refresh()
	c := g.controls(t)
	if b := c.Row.Blocks[0]; b.Kind != view.BlockControls || b.Caption != "A" || b.Label != "One" || b.Pos != "1/2" {
		t.Fatalf("A live: %+v", b)
	}
	if b := c.Row.Blocks[3]; b.Kind != view.BlockChoice || b.Start != 4 || b.Span != 4 || b.On != 0 {
		t.Errorf("choice %+v", b)
	}
	if b := c.Row.Blocks[0]; b.Above != "" || b.Below != "Two" {
		t.Errorf("the names above and below: %+v", b)
	}
	g.feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 3})
	if b := g.controls(t).Row.Blocks[0]; b.Label != "Two" || b.Pos != "2/2" || b.Above != "One" || b.Below != "" {
		t.Errorf("after a turn: %+v", b)
	}
	// "Two" has no block over dials 3 and 4: they show their panels.
	for i := 2; i < 4; i++ {
		if k := g.s.panel(i).Kind; k != view.PanelBlank {
			t.Errorf("part %d shows %v", i, k)
		}
	}
	g.down(0)
	g.up(0)
	if b := g.controls(t).Row.Blocks[0]; b.Label != "One" {
		t.Errorf("after a press: %+v", b)
	}
	// A tap on the controls block goes to the next controls, and wraps.
	g.feed(stripTap(50))
	g.feed(stripTap(150))
	if b := g.controls(t).Row.Blocks[0]; b.Label != "One" {
		t.Errorf("after two taps: %+v", b)
	}
	o.set("s0", "standby")
	g.refresh()
	if b := g.controls(t).Row.Blocks[0]; b.Kind != view.BlockText {
		t.Errorf("A asleep again: %+v", b)
	}
}

// A tap runs the block under its x. A choice sends the value of the part
// under the tap; a cycle sends the value after the value now. A failed
// action marks the block.
func TestControlsTapByX(t *testing.T) {
	g, o := newStripRig(t, "none")
	o.set("s0", "live")
	g.refresh()
	g.feed(stripTap(210))
	g.feed(stripTap(550))
	if got := g.r.took(); !slices.Contains(got, "play") || !slices.Contains(got, "mode Y") {
		t.Errorf("calls %q", got)
	}
	g.feed(stripTap(320))
	if b := g.controls(t).Row.Blocks[2]; !b.Warn {
		t.Errorf("the failed block %+v", b)
	}
	g.feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 1})
	before := len(g.r.took())
	g.feed(stripTap(250))
	if got := g.r.took()[before:]; !slices.Contains(got, "mode Y") {
		t.Errorf("the cycle sent %q", got)
	}
}

// With "change": "slide", the controls slide in over 380 ms, at a frame
// each 80 ms, and then rest.
func TestControlsSlide(t *testing.T) {
	g, o := newStripRig(t, "slide")
	o.set("s0", "live")
	g.refresh()
	g.feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 1})
	c := g.controls(t)
	if c.Dir != 1 || c.Row.Blocks[0].Label != "One" || c.Next.Blocks[0].Label != "Two" {
		t.Fatalf("at the start of the slide %+v %+v %v", c.Row.Blocks[0], c.Next.Blocks[0], c.Dir)
	}
	last := c.Shift
	for i := 0; i < 4; i++ {
		g.advance(80 * time.Millisecond)
		c = g.controls(t)
		if c.Dir != 0 {
			if c.Shift <= last {
				t.Fatalf("frame %d: shift %v after %v", i, c.Shift, last)
			}
			last = c.Shift
		}
	}
	g.advance(80 * time.Millisecond)
	if c := g.controls(t); c.Dir != 0 || c.Shift != 0 || c.Row.Blocks[0].Label != "Two" {
		t.Errorf("after the slide %+v", c)
	}
}

// bigConfig has a volume dial and a list dial, each with a big view.
const bigConfig = `{"dials": [
	{"panel": {"kind": "level", "label": "Volume"}, "status": ["vol"], "directions": {"left": "-", "right": "+"},
		"turn": ["vol", "{direction}"], "press": ["mute"], "big": {"hint": "Push: mute"}},
	{"list": {"source": ["input"], "label": "Input", "items": [
		{"value": "A", "label": "a"}, {"value": "B", "label": "b"}, {"value": "C", "label": "c"}, {"value": "D", "label": "d"},
		{"value": "E", "label": "e"}, {"value": "F", "label": "f"}, {"value": "G", "label": "g"}, {"value": "H", "label": "h"},
		{"value": "I", "label": "i"}], "select": ["pick", "{value}"]}, "big": {}},
	{"panel": {"kind": "level", "label": "Other"}, "status": ["vol"], "turn": ["other"]}]}`

func newBigRig(t *testing.T) *rig {
	t.Helper()
	o := &outputs{m: map[string]string{"vol": "ready\nvalue=40\nmax=100", "input": "C"}}
	g := newRig(t, bigConfig, map[string]func([]string) command.Output{"*": o.answer})
	g.e.Start()
	g.settle()
	return g
}

func turnDial(i, ticks int) input.Event {
	return input.Event{Kind: input.DialTurn, Index: i, Ticks: ticks}
}

// A turn of the volume dial opens the big view over the strip. It
// closes 2 s after the last turn, at a tap, and at the turn of another
// dial.
func TestBigLevelView(t *testing.T) {
	g := newBigRig(t)
	if p := g.s.panel(0); p.Kind == view.PanelBig {
		t.Fatal("open at the start")
	}
	g.feed(turnDial(0, 1))
	p := g.s.panel(0)
	if p.Kind != view.PanelBig || p.Big.Kind != view.BigLevel || p.Big.Caption != "Volume" || p.Big.Hint != "Push: mute" {
		t.Fatalf("after a turn %+v", p)
	}
	for i := 1; i < 4; i++ {
		if q := g.s.panel(i); q.Kind != view.PanelBig || q.Big.Part != i {
			t.Fatalf("part %d: %+v", i, q)
		}
	}
	g.advance(1500 * time.Millisecond)
	g.feed(turnDial(0, 1))
	g.advance(1500 * time.Millisecond)
	if g.s.panel(0).Kind != view.PanelBig {
		t.Fatal("closed 1.5 s after a turn")
	}
	g.advance(time.Second)
	if g.s.panel(0).Kind == view.PanelBig {
		t.Fatal("open 2.5 s after the last turn")
	}
	g.feed(turnDial(0, 1), stripTap(300))
	if g.s.panel(0).Kind == view.PanelBig {
		t.Fatal("open after a tap")
	}
	g.feed(turnDial(0, 1), turnDial(2, 1))
	if g.s.panel(0).Kind == view.PanelBig {
		t.Fatal("open after a turn of another dial")
	}
}

// The big list shows 4 tiles of the same size, 2 units each. The first turn shows
// the item now; then only the highlight moves, the row scrolls one tile
// at an edge and wraps round, with a seam where the last item joins the
// first. A push selects; a tap closes with no select; the end of the
// hold time selects an item other than the one now.
func TestBigListView(t *testing.T) {
	g := newBigRig(t)
	g.feed(turnDial(1, 1))
	b := g.s.panel(0).Big
	if b.Kind != view.BigList || b.Count != view.BigTiles || !b.Tiles[2].Selected || !b.Tiles[2].Now || b.Tiles[2].Name != "c" {
		t.Fatalf("first turn %+v", b.Tiles)
	}
	g.feed(turnDial(1, 6))
	b = g.s.panel(0).Big
	if b.Tiles[0].Name != "f" || !b.Tiles[3].Selected || b.Tiles[3].Name != "i" {
		t.Fatalf("at the right edge %+v", b.Tiles)
	}
	g.feed(turnDial(1, 1))
	b = g.s.panel(0).Big
	if b.Tiles[0].Name != "g" || !b.Tiles[3].Selected || b.Tiles[3].Name != "a" || !b.Tiles[3].Seam {
		t.Fatalf("after the wrap %+v", b.Tiles)
	}
	g.feed(stripTap(10))
	g.advance(3 * time.Second)
	if slices.ContainsFunc(g.r.took(), func(s string) bool { return strings.HasPrefix(s, "pick") }) {
		t.Fatalf("a tap selected: %q", g.r.took())
	}
	g.feed(turnDial(1, -1), turnDial(1, -1))
	g.down(1)
	g.up(1)
	if got := g.r.took(); !slices.Contains(got, "pick B") {
		t.Fatalf("a push sent %q", got)
	}
	g.feed(turnDial(1, 1), turnDial(1, 2))
	g.advance(2 * time.Second)
	if got := g.r.took(); !slices.Contains(got, "pick E") {
		t.Fatalf("the end of the hold sent %q", got)
	}
}

// navConfig has a controls dial, a volume dial with a big view, a list
// dial and a fourth dial, and one source with a navigation.
const navConfig = `{"dials": [
	{"id": "controls", "turn": {"action": "controls.next", "args": ["{direction}1"]}, "directions": {"left": "-", "right": "+"}},
	{"panel": {"kind": "level", "label": "Volume"}, "status": ["vol"], "turn": ["vol"], "big": {}},
	{"panel": {"kind": "level", "label": "Three"}, "status": ["vol"], "turn": ["three"], "press": ["three-push"]},
	{"panel": {"kind": "level", "label": "Four"}, "status": ["vol"], "turn": ["four"]}],
	"strip": {"sources": {"idle": {"label": "TV", "controls": [
		{"name": "Navigation", "navigation": {"up": ["up"], "down": ["down"], "left": ["left"], "right": ["right"],
			"ok": ["ok"], "back": ["back"], "rate": 50}},
		{"name": "Other", "blocks": [{"kind": "controls", "span": 2}]}]}}}}`

// The navigation takes dials 3 and 4: a turn to the right steps up or
// right, a turn to the left down or left, a push is OK or Back. Dial 2
// has no block over it: it shows its panel, and a turn of it shows its
// big view. Other controls give the dials back.
func TestNavigationDials(t *testing.T) {
	o := &outputs{m: map[string]string{"vol": "ready\nvalue=40\nmax=100"}}
	g := newRig(t, navConfig, map[string]func([]string) command.Output{"*": o.answer})
	g.e.Start()
	g.settle()
	if k := g.s.panel(1).Kind; k != view.PanelLevel {
		t.Fatalf("dial 2 shows %v", k)
	}
	if k := g.s.panel(2).Kind; k != view.PanelControls {
		t.Fatalf("dial 3 shows %v", k)
	}
	steps := func() []string {
		var out []string
		for _, c := range g.r.took() {
			switch c {
			case "up", "down", "left", "right", "ok", "back", "three", "three-push":
				out = append(out, c)
			}
		}
		return out
	}
	for _, ev := range []input.Event{turnDial(2, 1), turnDial(2, -1), turnDial(3, 1), turnDial(3, -1)} {
		g.feed(ev)
		g.advance(time.Second)
	}
	g.down(2)
	g.up(2)
	g.down(3)
	g.up(3)
	if got, want := steps(), []string{"up", "down", "right", "left", "ok", "back"}; !slices.Equal(got, want) {
		t.Errorf("steps %q, want %q", got, want)
	}
	g.feed(turnDial(1, 1))
	if p := g.s.panel(0); p.Kind != view.PanelBig {
		t.Errorf("a turn of dial 2 shows %v", p.Kind)
	}
	g.advance(3 * time.Second)
	if k := g.s.panel(1).Kind; k != view.PanelLevel {
		t.Errorf("after the big view, dial 2 shows %v", k)
	}
	g.feed(turnDial(0, 1))
	g.feed(turnDial(2, 1))
	g.down(2)
	g.up(2)
	if got := steps(); !slices.Equal(got[len(got)-2:], []string{"three", "three-push"}) {
		t.Errorf("after other controls: %q", got)
	}
	if k := g.s.panel(2).Kind; k != view.PanelLevel {
		t.Errorf("dial 3 shows %v over Other", k)
	}
}
