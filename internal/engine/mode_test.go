package engine

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

const modeConfig = `{"brightness": 60, "keyArea": {"inset": 3, "offset": {"x": -1}},
	"keys": [{"label": "Mic", "press": ["k"], "status": ["ks"], "refresh": ["audio"]}],
	"dials": [
		{"press": ["mic"], "status": ["ms"], "refresh": ["audio"], "panel": {"kind": "level", "label": "Mic"}},
		{"press": ["d1"], "panel": {"kind": "level", "label": "Volume"}},
		null,
		{"press": ["pause"], "panel": {"kind": "now-playing"}}],
	` + sleepOnDisplay + `}`

func modeAnswers() map[string]func([]string) command.Output {
	return map[string]func([]string) command.Output{"*": out("")}
}

// modeRig is a rig with the mode's config, started, and the looks that
// Save got.
type modeRig struct {
	*rig
	saved []config.Look
}

func newModeRig(t *testing.T) *modeRig {
	t.Helper()
	m := &modeRig{}
	m.rig = newRig(t, modeConfig, modeAnswers(), func(d *rigSetup) {
		d.Save = func(l config.Look) error { m.saved = append(m.saved, l); return nil }
	})
	m.e.Start()
	m.settle()
	return m
}

func (g *rig) feed(evs ...input.Event) {
	for _, ev := range evs {
		g.e.Feed(ev)
	}
	g.settle()
}

func (g *rig) down(i int) { g.feed(input.Event{Kind: input.DialDown, Index: i}) }
func (g *rig) up(i int)   { g.feed(input.Event{Kind: input.DialUp, Index: i}) }
func (g *rig) pressDial(i int) {
	g.down(i)
	g.up(i)
}
func (g *rig) turnDial(i, ticks int) {
	g.feed(input.Event{Kind: input.DialTurn, Index: i, Ticks: ticks})
}

// chord pushes dial 1 and dial 4 together and lets go.
func (g *rig) chord() {
	g.down(0)
	g.down(3)
	g.up(0)
	g.up(3)
}

func (g *rig) inMode() bool { return g.s.panel(0).Kind == view.PanelWheel }

func (g *rig) calls(cmd string) int {
	n := 0
	for _, c := range g.r.took() {
		if c == cmd {
			n++
		}
	}
	return n
}

// pick turns dial 1 and dial 2 to a section and a setting by name.
func (g *rig) pick(t *testing.T, section, setting string) {
	t.Helper()
	g.turnDial(0, -10)
	for i := 0; g.s.panel(0).Wheel.Cur != section; i++ {
		if i > 10 {
			t.Fatalf("no section %q", section)
		}
		g.turnDial(0, 1)
	}
	g.turnDial(1, -100)
	for i := 0; g.s.panel(1).Wheel.Cur != setting; i++ {
		if i > 100 {
			t.Fatalf("no setting %q in %q", setting, section)
		}
		g.turnDial(1, 1)
	}
}

func (g *rig) value() view.Value { return g.s.panel(2).Value }

func (g *rig) layout() theme.Layout {
	l, _ := g.s.look()
	return l
}

func TestChordDialPressesOnReleaseOnce(t *testing.T) {
	g := newModeRig(t)
	g.down(0)
	if g.calls("mic") != 0 {
		t.Fatal("dial 1 acted on push")
	}
	g.up(0)
	g.up(0) // a second release does nothing
	if g.calls("mic") != 1 {
		t.Errorf("mic %d times", g.calls("mic"))
	}
	g.pressDial(3)
	if g.calls("pause") != 1 {
		t.Errorf("pause %d times", g.calls("pause"))
	}
	// A strip tap acts at once; the other dials act on push.
	g.feed(input.Event{Kind: input.StripTap, Index: 0})
	g.down(1)
	if g.calls("mic") != 2 || g.calls("d1") != 1 {
		t.Errorf("calls %q", g.r.took())
	}
	if g.inMode() {
		t.Error("in the mode")
	}
}

func TestChordEntersInBothOrders(t *testing.T) {
	for _, order := range [][2]int{{0, 3}, {3, 0}} {
		g := newModeRig(t)
		g.down(order[0])
		g.advance(ChordWindow)
		g.down(order[1])
		if !g.inMode() {
			t.Fatalf("%v: not in the mode", order)
		}
		g.up(order[0])
		g.up(order[1])
		if g.calls("mic")+g.calls("pause") != 0 {
			t.Errorf("%v: the chord ran %q", order, g.r.took())
		}
		if !g.inMode() {
			t.Errorf("%v: the release left the mode", order)
		}
	}
}

func TestSlowChordIsTwoPresses(t *testing.T) {
	g := newModeRig(t)
	g.down(0)
	g.advance(ChordWindow + time.Millisecond)
	g.down(3)
	if g.inMode() {
		t.Fatal("in the mode")
	}
	g.up(0)
	g.up(3)
	if g.calls("mic") != 1 || g.calls("pause") != 1 {
		t.Errorf("calls %q", g.r.took())
	}
}

func TestModeTakesAllInput(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	before := len(g.r.took())
	g.feed(input.Event{Kind: input.KeyDown, Index: 0}, input.Event{Kind: input.KeyUp, Index: 0})
	g.pressDial(1)
	g.pressDial(2)
	g.feed(input.Event{Kind: input.StripTap, Index: 1})
	g.turnDial(1, 1)
	if n := len(g.r.took()); n != before {
		t.Errorf("commands ran: %q", g.r.took()[before:])
	}
	// A status that refreshes updates the control, not the panel.
	g.t.fire("audio")
	g.settle()
	if len(g.r.took()) == before {
		t.Fatal("no refresh ran")
	}
	if !g.inMode() || g.s.panel(1).Kind != view.PanelWheel {
		t.Errorf("a control drew over the mode: %+v", g.s.panel(0))
	}
	// The keys still show the faces.
	if k, _ := g.s.key(0); k.Kind != view.KeyFace || k.Face.Label != "Mic" || k.Area != (view.KeyArea{Inset: 3, X: -1}) {
		t.Errorf("key %+v", k)
	}
}

func TestTurnsStopAndPressesWrap(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.turnDial(0, -3)
	if w := g.s.panel(0).Wheel; w.Index != 0 || w.Cur != "Theme" || w.Count != 9 || w.Prev != "" || w.Next != "Keys" {
		t.Errorf("first %+v", w)
	}
	g.turnDial(0, 10)
	if w := g.s.panel(0).Wheel; w.Cur != "Deck" || w.Next != "" {
		t.Errorf("last %+v", w)
	}
	g.pressDial(0)
	if w := g.s.panel(0).Wheel; w.Cur != "Theme" {
		t.Errorf("press did not wrap: %+v", w)
	}
	g.pressDial(0)
	g.turnDial(1, -1)
	if w := g.s.panel(1).Wheel; w.Cur != "Zoom" || w.Caption != "Keys" {
		t.Errorf("settings %+v", w)
	}
	g.turnDial(1, 100)
	g.pressDial(1)
	if w := g.s.panel(1).Wheel; w.Cur != "Zoom" {
		t.Errorf("setting press did not wrap: %+v", w)
	}
}

func TestValueStepsAndRefusal(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Keys", "Label size")
	g.turnDial(2, 1)
	if l := g.layout(); l.Key.Label != 26.5 {
		t.Fatalf("label %v", l.Key.Label)
	}
	if v := g.value(); v.Value != "26.5px" || v.Was != "was 26px" || !v.HasBar || v.Range != "8px – 40px" || v.Hint != "press: reset" {
		t.Errorf("value %+v", v)
	}
	if !g.s.panel(1).Wheel.CurDot || !g.s.panel(0).Wheel.CurDot {
		t.Error("no change dot")
	}
	// Up to the last size that fits, then a refusal.
	g.turnDial(2, 40)
	got := g.layout().Key.Label
	if got <= 26.5 || got >= 40 {
		t.Fatalf("label %v", got)
	}
	if err := config.CheckLayout(g.layout()); err != nil {
		t.Errorf("the deck shows a layout that does not fit: %v", err)
	}
	if r := g.value().Refusal; r != "key content too tall" {
		t.Errorf("refusal %q", r)
	}
	g.advance(WarnFor * time.Millisecond)
	if r := g.value().Refusal; r != "" {
		t.Errorf("refusal still shows: %q", r)
	}
	// At a bound, the reason is the bound.
	g.pick(t, "Keys", "Corners")
	g.turnDial(2, -100)
	if v := g.value(); v.Value != "0px" || v.Refusal != "min 0px" {
		t.Errorf("min %+v", v)
	}
	// Reset to the base value.
	g.pick(t, "Keys", "Label size")
	g.pressDial(2)
	if l := g.layout(); l.Key.Label != 26 || g.value().Was != "" {
		t.Errorf("reset %v %+v", l.Key.Label, g.value())
	}
}

func TestWeightsAreChoices(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Keys", "Label weight")
	g.turnDial(2, 5)
	if v := g.value(); v.Value != "700" || v.Was != "was 600" || v.HasBar || v.Range != "500 / 600 / 700" {
		t.Errorf("turn %+v", v)
	}
	g.pressDial(2)
	if l := g.layout(); l.Key.LabelWeight != 500 {
		t.Errorf("press did not wrap: %v", l.Key.LabelWeight)
	}
}

func TestZoom(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Keys", "Zoom")
	g.turnDial(2, 1)
	k := g.layout().Key
	if k.Icon != 56.5 || k.Label != 27.5 || k.Sub != 18 || k.MinLabel != 12.5 || k.IconToLabel != 8.5 || k.LabelToSub != 8.5 {
		t.Errorf("105 %%: %+v", k)
	}
	if v := g.value(); v.Value != "105%" || v.Was != "was 100%" {
		t.Errorf("value %+v", v)
	}
	// The defaults fill the face: 110 % does not fit.
	g.turnDial(2, 1)
	if v := g.value(); v.Value != "105%" || v.Refusal != "key content too tall" || g.layout().Key != k {
		t.Errorf("110 %%: %+v", v)
	}
	if k.StrokeWidth != 2 || k.Radius != 12 {
		t.Errorf("zoom changed other values: %+v", k)
	}
	g.pressDial(2)
	if k := g.layout().Key; k != theme.Defaults().Key {
		t.Errorf("reset %+v", k)
	}
	// The zoom is not saved itself: only the values it set.
	g.turnDial(2, -1)
	g.chord()
	if len(g.saved) != 1 || g.saved[0].Theme.Key.Icon != 51.5 {
		t.Errorf("saved %+v", g.saved)
	}
}

func TestKeyAreaAndTestPattern(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Key area", "Inset")
	g.turnDial(2, -2)
	// A smaller inset pulls the offset in.
	if k, _ := g.s.key(0); k.Area != (view.KeyArea{Inset: 1, X: -1}) {
		t.Errorf("area %+v", k.Area)
	}
	g.turnDial(2, -1)
	if k, _ := g.s.key(0); k.Area != (view.KeyArea{}) {
		t.Errorf("area %+v", k.Area)
	}
	g.pick(t, "Key area", "Offset X")
	g.turnDial(2, 1)
	if r := g.value().Refusal; r != "offset is at most the inset" {
		t.Errorf("refusal %q", r)
	}
	g.pick(t, "Key area", "Test pattern")
	g.pressDial(2)
	if k, _ := g.s.key(0); k.Kind != view.KeyCalibration {
		t.Errorf("key %+v", k)
	}
	if k, _ := g.s.key(5); k.Kind != view.KeyCalibration {
		t.Errorf("blank key %+v", k)
	}
	if p := g.s.panel(3); p.Kind != view.PanelTestPattern || !p.Last {
		t.Errorf("panel 4 %+v", p)
	}
	if v := g.value(); v.Value != "On" || v.Was != "" {
		t.Errorf("value %+v", v)
	}
	g.turnDial(2, -1)
	if k, _ := g.s.key(0); k.Kind != view.KeyFace {
		t.Errorf("key %+v", k)
	}
}

func TestBrightnessIsLive(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Deck", "Brightness")
	g.turnDial(2, 2)
	if _, b := g.s.look(); b != 70 {
		t.Errorf("brightness %d", b)
	}
	g.feed(input.Event{Kind: input.DialDown, Index: 0}, input.Event{Kind: input.DialDown, Index: 3})
	g.advance(DiscardAfter)
	if _, b := g.s.look(); b != 60 {
		t.Errorf("discard: brightness %d", b)
	}
}

func TestCompare(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Keys", "Label size")
	g.turnDial(2, 2)
	edited := g.layout()
	// A held key shows the config's values.
	g.feed(input.Event{Kind: input.KeyDown, Index: 4})
	if g.layout() != theme.Defaults() || !g.s.panel(0).Wheel.Nix || !g.value().Nix {
		t.Errorf("held: %+v", g.layout().Key)
	}
	g.feed(input.Event{Kind: input.KeyUp, Index: 4})
	if g.layout() != edited || g.value().Nix {
		t.Error("release did not go back")
	}
	// The Compare setting does the same, hands free.
	g.pick(t, "Deck", "Compare")
	g.turnDial(2, 1)
	if v := g.value(); g.layout() != theme.Defaults() || v.Value != "Nix" || !v.Amber || !v.Nix {
		t.Errorf("compare %+v", v)
	}
	g.pressDial(2)
	if g.layout() != edited {
		t.Error("press did not go back")
	}
	g.pressDial(2)
	// A change of another setting first goes back to Edited, and does
	// nothing else.
	g.pick(t, "Keys", "Label size")
	g.turnDial(2, 1)
	if g.layout() != edited {
		t.Errorf("label %v", g.layout().Key.Label)
	}
	g.turnDial(2, 1)
	if l := g.layout().Key.Label; l != 27.5 {
		t.Errorf("label %v", l)
	}
	// Leaving saves the edited values, never the compared ones.
	g.pick(t, "Deck", "Compare")
	g.pressDial(2)
	g.chord()
	if len(g.saved) != 1 || g.saved[0].Theme.Key.Label != 27.5 {
		t.Errorf("saved %+v", g.saved)
	}
}

func TestResetAll(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -3)
	g.pick(t, "Deck", "Brightness")
	g.turnDial(2, 1)
	g.pick(t, "Deck", "Reset all")
	if v := g.value(); v.Value != "2 changes" {
		t.Errorf("value %+v", v)
	}
	g.pressDial(2)
	if l, b := g.s.look(); l != theme.Defaults() || b != 60 {
		t.Errorf("look %+v %d", l, b)
	}
	if g.s.panel(0).Wheel.PrevDot || g.s.panel(0).Wheel.CurDot {
		t.Error("dots after reset")
	}
}

func TestLeaveSavesAndRedraws(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -4)
	g.chord()
	if g.inMode() {
		t.Fatal("still in the mode")
	}
	if len(g.saved) != 1 || g.saved[0].Theme.Panel.PadTop != 10 || g.saved[0].Brightness != 60 {
		t.Errorf("saved %+v", g.saved)
	}
	if p := g.s.panel(0); p.Kind != view.PanelLevel || p.Level.Label != "Mic" {
		t.Errorf("panel 0 %+v", p)
	}
	if p := g.s.panel(3); p.Kind != view.PanelNowPlaying || !p.Last {
		t.Errorf("panel 3 %+v", p)
	}
	if g.layout().Panel.PadTop != 10 {
		t.Error("the new look does not show")
	}
	// The release of the chord ran nothing, and the dials work again.
	if g.calls("mic")+g.calls("pause") != 0 {
		t.Errorf("calls %q", g.r.took())
	}
	g.pressDial(0)
	if g.calls("mic") != 1 {
		t.Error("dial 1 does not work after the mode")
	}
	// Nothing changed in a second session: nothing to save.
	g.chord()
	g.chord()
	if len(g.saved) != 1 {
		t.Errorf("saved %d times", len(g.saved))
	}
}

func TestHeldChordDiscards(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -4)
	g.down(0)
	g.down(3)
	g.advance(DiscardAfter - time.Millisecond)
	if !g.inMode() {
		t.Fatal("left early")
	}
	g.advance(time.Millisecond)
	if g.inMode() {
		t.Fatal("still in the mode")
	}
	g.up(0)
	g.up(3)
	if len(g.saved) != 0 || g.layout() != theme.Defaults() || g.calls("mic")+g.calls("pause") != 0 {
		t.Errorf("saved %+v, layout %+v, calls %q", g.saved, g.layout().Panel, g.r.took())
	}
	if g.inMode() {
		t.Error("the release entered the mode")
	}
}

func TestIdleSaves(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -1)
	g.advance(IdleFor - time.Second)
	g.turnDial(2, -1) // input starts the time again
	g.advance(IdleFor - time.Second)
	if !g.inMode() {
		t.Fatal("left while in use")
	}
	g.advance(time.Second)
	if g.inMode() || len(g.saved) != 1 || g.saved[0].Theme.Panel.PadTop != 12 {
		t.Errorf("saved %+v", g.saved)
	}
}

func TestLostSaves(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -1)
	g.down(0) // held when the deck goes
	g.feed(input.Event{Kind: input.Lost})
	if g.inMode() || len(g.saved) != 1 {
		t.Errorf("saved %+v", g.saved)
	}
	g.up(0) // the deck forgot the push
	if g.calls("mic") != 0 {
		t.Error("a release after the loss pressed")
	}
}

func TestStopInModeSaves(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -1)
	g.e.Stop()
	if len(g.saved) != 1 {
		t.Errorf("saved %+v", g.saved)
	}
}

func TestSampleFollowsTheSection(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Now playing", "Title")
	if p := g.s.panel(3); p.Kind != view.PanelNowPlaying || !p.NowPlaying.HasTrack {
		t.Errorf("sample %+v", p)
	}
	g.turnDial(3, -5)
	if p := g.s.panel(3); p.Kind != view.PanelLevel || !p.Level.HasValue {
		t.Errorf("sample %+v", p)
	}
	g.pressDial(3)
	if p := g.s.panel(3); p.Kind != view.PanelBalance {
		t.Errorf("sample %+v", p)
	}
	kinds := []view.PanelKind{}
	for range 3 {
		g.pressDial(3)
		kinds = append(kinds, g.s.panel(3).Kind)
	}
	if !slices.Equal(kinds, []view.PanelKind{view.PanelNowPlaying, view.PanelLevel, view.PanelBalance}) {
		t.Errorf("press does not wrap: %v", kinds)
	}
}

func (g *rig) tune() view.Tune { return g.s.panel(3).Tune }

func (g *rig) palette() view.Wheel { return g.s.panel(2).Wheel }

// Dial 3 lists the palette in a colour: Nix, the swatches and Custom. A
// turn stops at the ends; a press goes back to Nix.
func TestColourPalette(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Colours", "Active")
	w := g.palette()
	if g.s.panel(2).Kind != view.PanelWheel || w.Caption != "Palette" || w.Cur != "Nix" || w.Count != 20 || w.CurChip != "#2BD46A" || w.Next != "Green" || w.CurDot {
		t.Errorf("palette %+v", w)
	}
	if p := g.s.panel(3); p.Kind != view.PanelTune || p.Tune.Color != "active" || p.Tune.Channel != 0 {
		t.Errorf("tune %+v", p)
	}
	if s := g.s.panel(1).Wheel; s.Caption != "Colours" || s.CurChip != "#2BD46A" || s.Next != "On" || s.NextChip != "#FFB000" {
		t.Errorf("settings %+v", s)
	}
	// Green is the Nix colour: no change.
	g.turnDial(2, 1)
	if w := g.palette(); w.Cur != "Green" || w.CurDot || g.layout().Colors != (theme.Colors{}) {
		t.Errorf("green %+v %+v", w, g.layout().Colors)
	}
	g.turnDial(2, 2)
	if w := g.palette(); w.Cur != "Teal" || !w.CurDot || w.CurChip != "#14C8B4" || g.layout().Colors.Active != "#14C8B4" {
		t.Errorf("teal %+v %+v", w, g.layout().Colors)
	}
	if s := g.s.panel(1).Wheel; !s.CurDot || s.CurChip != "#14C8B4" || !g.s.panel(0).Wheel.CurDot {
		t.Errorf("dots %+v", s)
	}
	// Black is the last swatch.
	g.turnDial(2, 15)
	if w := g.palette(); w.Cur != "Black" || w.Next != "Custom" || g.layout().Colors.Active != "#1B1C1F" {
		t.Errorf("black %+v", w)
	}
	// Custom is there at once. With no tune yet, it is the colour that
	// showed when the mode began (the green of Active), not Black.
	g.turnDial(2, 100)
	if w := g.palette(); w.Cur != "Custom" || w.Refusal != "" || w.CurChip != "#2BD46A" || g.layout().Colors.Active != "" {
		t.Errorf("custom %+v %+v", w, g.layout().Colors)
	}
	// A tune starts from that colour.
	if tu := g.tune(); tu.Color != "active" {
		t.Errorf("tune %+v", tu)
	}
	g.turnDial(2, 1)
	if w := g.palette(); w.Cur != "Custom" || w.Refusal != "" {
		t.Errorf("past the end %+v", w)
	}
	g.turnDial(2, -100)
	if w := g.palette(); w.Cur != "Nix" || g.layout().Colors != (theme.Colors{}) {
		t.Errorf("start %+v", w)
	}
	g.turnDial(2, 5)
	g.pressDial(2)
	if w := g.palette(); w.Cur != "Nix" || g.layout().Colors != (theme.Colors{}) {
		t.Errorf("reset %+v", w)
	}
}

// Dial 4 tunes the colour: a turn changes one channel and makes it
// Custom, a press steps H, S, L. The hue wraps; S and L stop.
func TestColourTune(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Colours", "Active")
	h0, s0, l0 := theme.HSLOf("#2BD46A")
	h0, s0, l0 = math.Round(h0), math.Round(s0), math.Round(l0)
	if tu := g.tune(); tu.H != h0 || tu.S != s0 || tu.L != l0 {
		t.Errorf("start %+v", tu)
	}
	g.turnDial(3, 5)
	want := theme.HexOfHSL(h0+10, s0, l0)
	if g.layout().Colors.Active != want || g.tune().H != h0+10 {
		t.Errorf("hue %v %+v", g.layout().Colors.Active, g.tune())
	}
	if w := g.palette(); w.Cur != "Custom" || w.Index != 19 || w.CurChip != want || w.Next != "" {
		t.Errorf("custom %+v", w)
	}
	// The hue wraps.
	g.turnDial(3, 120)
	if h := g.tune().H; h != math.Mod(h0+250, 360) {
		t.Errorf("wrap %v", h)
	}
	g.turnDial(3, -120)
	if h := g.tune().H; h != h0+10 {
		t.Errorf("back %v", h)
	}
	// S stops at 100 %, and says so.
	g.pressDial(3)
	if c := g.tune().Channel; c != 1 {
		t.Errorf("channel %d", c)
	}
	g.turnDial(3, 200)
	if tu := g.tune(); tu.S != 100 || tu.H != h0+10 || g.palette().Refusal != "" {
		t.Errorf("max %+v", tu)
	}
	g.turnDial(3, 1)
	if g.palette().Refusal != "max 100%" {
		t.Errorf("refusal %+v", g.palette())
	}
	g.pressDial(3)
	g.turnDial(3, -10)
	if tu := g.tune(); tu.Channel != 2 || tu.L != l0-10 || tu.S != 100 {
		t.Errorf("light %+v", tu)
	}
	custom := g.layout().Colors.Active
	g.pressDial(3)
	if c := g.tune().Channel; c != 0 {
		t.Errorf("press did not wrap: %d", c)
	}
	// Dial 3 can go back to the Custom colour after a swatch.
	g.turnDial(2, -1)
	if w := g.palette(); w.Cur != "Black" {
		t.Errorf("black %+v", w)
	}
	g.turnDial(2, 1)
	if w := g.palette(); w.Cur != "Custom" || g.layout().Colors.Active != custom {
		t.Errorf("custom again %+v", w)
	}
	// The other sections keep the sample on dial 4.
	g.pick(t, "Deck", "Brightness")
	g.turnDial(3, 1)
	if p := g.s.panel(3); p.Kind == view.PanelTune {
		t.Error("tune outside Colours")
	}
	// Leaving saves the colour.
	g.chord()
	if len(g.saved) != 1 || g.saved[0].Theme.Colors.Active != custom {
		t.Errorf("saved %+v", g.saved)
	}
}

// The compare with the config and Reset all cover the colours.
func TestColourCompareAndReset(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Colours", "Mix left")
	g.turnDial(2, 8) // Violet
	if c := g.layout().Colors; c.Left != "#A66BFF" {
		t.Fatalf("colors %+v", c)
	}
	g.feed(input.Event{Kind: input.KeyDown, Index: 4})
	if g.layout() != theme.Defaults() || !g.palette().Nix || !g.tune().Nix {
		t.Errorf("held %+v", g.layout().Colors)
	}
	g.feed(input.Event{Kind: input.KeyUp, Index: 4})
	// In Compare, a tune first goes back to the edited values.
	g.pick(t, "Deck", "Compare")
	g.pressDial(2)
	g.pick(t, "Colours", "Mix left")
	g.turnDial(3, 1)
	if c := g.layout().Colors; c.Left != "#A66BFF" {
		t.Errorf("compare tune %+v", c)
	}
	g.pick(t, "Deck", "Reset all")
	if v := g.value(); v.Value != "1 change" {
		t.Errorf("changes %+v", v)
	}
	g.pressDial(2)
	if g.layout() != theme.Defaults() {
		t.Errorf("reset %+v", g.layout().Colors)
	}
}

// The Theme section is first. Dial 3 cycles the presets on the deck at
// once, and the live and on styles follow the preset until they are
// set.
func TestThemeSectionCyclesThePresets(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	if w := g.s.panel(1).Wheel; w.Caption != "Theme" || w.Cur != "Preset" || w.Next != "Live style" {
		t.Fatalf("settings %+v", w)
	}
	if v := g.value(); v.Value != "Native" || v.Range != "Native / Night ink / Colours" {
		t.Errorf("value %+v", v)
	}
	g.turnDial(2, 1)
	if l := g.layout(); l.Colors.Preset != "night" || l.LiveStyle() != theme.LiveOutline {
		t.Errorf("night %+v", l.Colors)
	}
	if v := g.value(); v.Value != "Night ink" || v.Was != "was Native" || !g.s.panel(0).Wheel.CurDot {
		t.Errorf("value %+v", v)
	}
	g.turnDial(2, 5)
	if l := g.layout(); l.Colors.Preset != "colours" || l.LiveStyle() != theme.LiveFill {
		t.Errorf("colours %+v", l.Colors)
	}
	g.pressDial(2)
	if l := g.layout(); l.Colors.Preset != "" {
		t.Errorf("press did not wrap: %+v", l.Colors)
	}
	// Outline on native, then night: the outline stays, as night's own.
	g.pressDial(1)
	g.pressDial(2)
	if l := g.layout(); l.Key.LiveStyle != theme.LiveOutline || g.value().Value != "Outline" {
		t.Errorf("outline %+v", l.Key)
	}
	// The on style follows the preset too: tone on native.
	g.pressDial(1)
	if v := g.value(); v.Value != "Tone" || v.Range != "Tone / Corners" {
		t.Errorf("on style %+v", v)
	}
	g.pressDial(1)
	g.turnDial(2, 1)
	g.chord()
	if len(g.saved) != 1 || g.saved[0].Theme.Colors.Preset != "night" || g.saved[0].Theme.LiveStyle() != theme.LiveOutline ||
		g.saved[0].Theme.OnStyle() != theme.OnCorners || g.saved[0].Theme.Key.OnStyle != "" {
		t.Errorf("saved %+v", g.saved)
	}
}
