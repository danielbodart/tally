package render

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

func blockRow(blocks ...view.Block) view.Row {
	var r view.Row
	at := 0
	for _, b := range blocks {
		b.Start = at
		at += b.Span
		if b.On == 0 && b.Kind != view.BlockChoice && b.Kind != view.BlockCycle {
			b.On = -1
		}
		if b.Pressed == 0 {
			b.Pressed = -1
		}
		r.Blocks[r.Count] = b
		r.Count++
	}
	return r
}

func parts(p ...string) ([view.MaxParts]string, int) {
	var out [view.MaxParts]string
	return out, copy(out[:], p)
}

func blockCases() []goldenPanel {
	// The controls of the Blu-ray player, in order: each controls block
	// names the controls above and below it.
	order := []string{"Transport", "Navigation", "Menus", "Sound", "Picture"}
	ctl := func(name, pos string) view.Block {
		b := view.Block{Kind: view.BlockControls, Span: 2, Caption: "Blu-ray", Label: name, Pos: pos}
		for i, o := range order {
			if o == name && i > 0 {
				b.Above = order[i-1]
			}
			if o == name && i+1 < len(order) {
				b.Below = order[i+1]
			}
		}
		return b
	}
	btn := func(label, ic string) view.Block {
		b := view.Block{Kind: view.BlockButton, Span: 1, Label: label}
		if ic != "" {
			b.Icon = icon(ic)
		}
		return b
	}
	transport := blockRow(ctl("Transport", "1/4"), btn("Prev", "previous"), btn("Rewind", "rewind"), btn("Play", "play-pause"),
		btn("Forward", "fast-forward"), btn("Next", "next"), btn("Stop", "stop"))
	modes, n := parts("Movie", "Music", "Stereo", "Game", "Direct")
	sound := blockRow(ctl("Sound", "4/4"), view.Block{Kind: view.BlockCycle, Span: 4, Label: "Sound mode", Value: "Stereo", Parts: modes, Count: n, On: 2},
		btn("Dialog+", ""), view.Block{Kind: view.BlockButton, Span: 1, Label: "Night", Pressed: 0, Warn: true})
	colours, cn := parts("Red", "Green", "Yellow", "Blue")
	ch := view.Block{Kind: view.BlockChoice, Span: 4, Label: "Colour keys", Parts: colours, Count: cn, On: -1, Pressed: 1}
	ch.Colors[0], ch.Colors[1], ch.Colors[2], ch.Colors[3] = "#E5484D", "#2BD46A", "#F5D90A", "#3E8BFF"
	menus := blockRow(ctl("Menus", "3/4"), view.Block{Kind: view.BlockButton, Span: 2, Label: "Home", Icon: icon("home")}, ch)
	pic, pn := parts("Dynamic", "Natural", "Cinema")
	wide := blockRow(ctl("Picture", "5/5"), view.Block{Kind: view.BlockChoice, Span: 6, Label: "Colour mode", Parts: pic, Count: pn, On: 2})
	lines, ln := parts("Denon · off", "Projector · off", "Sky · asleep", "PC · ready")
	st := view.Block{Kind: view.BlockStatus, Span: 4, Parts: lines, Count: ln}
	st.Tones[0], st.Tones[1], st.Tones[2] = "dim", "dim", "dim"
	idle := blockRow(view.Block{Kind: view.BlockText, Span: 4, Caption: "Nothing live", Label: "Push an input key above"}, st)
	controls := func(c view.Controls) view.Panel { return view.Panel{Kind: view.PanelControls, Controls: c} }
	return []goldenPanel{
		{"transport", controls(view.Controls{Row: transport})},
		{"sound", controls(view.Controls{Row: sound})},
		{"menus", controls(view.Controls{Row: menus})},
		{"choice-6", controls(view.Controls{Row: wide})},
		{"nothing-live", controls(view.Controls{Row: idle})},
	}
}

func bigCases() []goldenPanel {
	big := func(b view.Big) view.Panel { return view.Panel{Kind: view.PanelBig, Big: b} }
	vol := view.Big{Kind: view.BigLevel, Caption: "Volume", Value: "46", Unit: "%", Fraction: 0.46, Detail: "-34 dB", Hint: "Push: mute", Left: 0.6}
	muted := vol
	muted.Muted, muted.Left = true, 0
	bright := view.Big{Kind: view.BigLevel, Caption: "Brightness", Value: "70", Unit: "%", Fraction: 0.7, Icon: icon("bulb"), Hint: "Push: night 10%"}
	list := view.Big{Kind: view.BigList, Count: view.BigTiles, Left: 1}
	names := [][2]string{{"BD", "Blu-ray"}, {"GAME", "Switch"}, {"MPLAY", "Google TV"}, {"TV", "TV Audio"}}
	for i, n := range names {
		list.Tiles[i] = view.Tile{Caption: n[0], Name: n[1]}
	}
	list.Tiles[0].Now, list.Tiles[0].Live = true, true
	list.Tiles[3].Selected = true
	wrap := view.Big{Kind: view.BigList, Count: view.BigTiles, Left: 1}
	for i, n := range [][2]string{{"AUX1", "AUX1"}, {"AUX2", "PC"}, {"CD", "CD"}, {"SAT/CBL", "Sky"}} {
		wrap.Tiles[i] = view.Tile{Caption: n[0], Name: n[1]}
	}
	wrap.Tiles[3].Seam, wrap.Tiles[3].Selected = true, true
	wrap.Tiles[1].Now, wrap.Tiles[1].Live = true, true
	return []goldenPanel{
		{"volume", big(vol)},
		{"volume-muted", big(muted)},
		{"brightness", big(bright)},
		{"inputs", big(list)},
		{"inputs-wrap", big(wrap)},
	}
}

// The controls and the big views as one image each, and each part as
// the panels draw it: a part holds the blocks (or tiles) over its panel
// and no other.
func TestStripBlockViewsAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	whole := func(p view.Panel) string {
		if p.Kind == view.PanelBig {
			return r.BigStrip(p.Big)
		}
		return r.ControlsStrip(p.Controls)
	}
	cases := append(blockCases(), bigCases()...)
	checkPanelGoldens(t, "blocks", cases, whole)
	for _, c := range cases {
		for part := 0; part < 4; part++ {
			c.panel.Controls.Part, c.panel.Big.Part = part, part
			got := r.Panel(c.panel)
			check := func(what, drawn string, over bool) {
				if strings.Contains(got, drawn) != over {
					t.Errorf("%s part %d: %s over the panel %v, in the part %v", c.name, part, what, over, !over)
				}
			}
			row := c.panel.Controls.Row
			for _, bk := range row.Blocks[:row.Count] {
				check(bk.Label, r.block(bk), bk.Start < 2*part+2 && bk.Start+bk.Span > 2*part)
			}
			big := c.panel.Big
			if big.Kind == view.BigList {
				for i, tl := range big.Tiles[:big.Count] {
					check(tl.Name, r.tile(float64(i*view.TileUnits*view.UnitWidth), tl), i == part || tl.Seam && i == part+1)
				}
			}
		}
	}
}

// queueCases are the work queue of a press: a block for each task,
// while it runs (each state of a check), with a failure, when one task is
// left, and with more tasks than fit.
func queueCases() []goldenPanel {
	q := func(kind view.StripKind, more int, reason string, steps ...view.StripStep) view.Panel {
		s := view.Strip{Kind: kind, Title: "Sky", Queue: true, Total: len(steps) + more, Focus: -1, Reason: reason, More: more}
		s.Count = copy(s.Steps[:], steps)
		return view.Panel{Kind: view.PanelStrip, Strip: s}
	}
	st := func(name string, status view.StepStatus, detail string) view.StripStep {
		return view.StripStep{Name: name, Status: status, Detail: detail}
	}
	running := q(view.StripProgress, 0, "",
		st("Denon on", view.StepDone, ""), st("Input SAT/CBL", view.StepRunning, ""),
		st("Projector on", view.StepChecking, "warming"), st("Sky on", view.StepSent, ""))
	failed := q(view.StripError, 0, "projector is still standby after 1m0s; want on",
		st("Projector on", view.StepFailed, "projector is still standby after 1m0s; want on"), st("Sky on", view.StepChecking, ""),
		st("Google TV standby", view.StepPending, ""))
	last := q(view.StripProgress, 0, "", st("Sky on", view.StepChecking, "standby"))
	more := q(view.StripProgress, 3, "",
		st("Projector on", view.StepFailed, "no reply"), st("Sky on", view.StepChecking, ""), st("Blu-ray standby", view.StepPending, ""))
	unchecked := q(view.StripProgress, 0, "", st("Sky back", view.StepUnchecked, ""), st("Switch standby", view.StepSkipped, ""))
	return []goldenPanel{
		{"queue-running", running},
		{"queue-failed", failed},
		{"queue-last", last},
		{"queue-more", more},
		{"queue-unchecked", unchecked},
	}
}

func TestWorkQueueIsTheGolden(t *testing.T) {
	r := Renderer{M: measurer(t)}
	checkPanelGoldens(t, "blocks", queueCases(), func(p view.Panel) string { return r.Strip(p.Strip) })
}

// The dot of a status line takes the colour of its tone from the theme,
// with the live style: an outlined active line in white has a white dot.
func TestStatusDotFollowsTheTheme(t *testing.T) {
	m := measurer(t)
	lines, n := parts("Sky · live", "PC · ready")
	st := view.Block{Kind: view.BlockStatus, Span: 4, Parts: lines, Count: n}
	st.Tones[0] = "active"
	l := theme.Defaults()
	l.SetLiveStyle(theme.LiveOutline)
	f, _ := theme.ColorFieldOf("active")
	f.Set(&l.Colors, "#FFFFFF")
	got := Renderer{M: m, Layout: l}.block(st)
	if !strings.Contains(got, `r="4" fill="#FFFFFF"`) {
		t.Errorf("a live line has no white dot: %s", got)
	}
}
