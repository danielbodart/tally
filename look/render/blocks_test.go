package render

import (
	"strings"
	"testing"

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
	st.Colors[3] = "#A5A8AE"
	idle := blockRow(view.Block{Kind: view.BlockText, Span: 4, Caption: "Nothing live", Label: "Push an input key above"}, st)
	controls := func(c view.Controls) view.Panel { return view.Panel{Kind: view.PanelControls, Controls: c} }
	return []goldenPanel{
		{"transport", controls(view.Controls{Row: transport})},
		{"sound", controls(view.Controls{Row: sound})},
		{"menus", controls(view.Controls{Row: menus})},
		{"choice-6", controls(view.Controls{Row: wide})},
		{"nothing-live", controls(view.Controls{Row: idle})},
		{"slide", controls(view.Controls{Row: transport, Next: menus, Shift: 0.4, Dir: 1})},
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

// queueCases are the work queue of a press: while it runs (each state
// of a check), when all is done, when a step failed, and with more steps
// than fit (the finished ones collapse into one chip).
func queueCases() []goldenPanel {
	q := func(kind view.StripKind, done int, reason string, steps ...view.StripStep) view.Panel {
		s := view.Strip{Kind: kind, Title: "Sky", Queue: true, Done: done, Total: len(steps), Focus: -1, Reason: reason}
		s.Count = copy(s.Steps[:], steps)
		return view.Panel{Kind: view.PanelStrip, Strip: s}
	}
	st := func(name string, status view.StepStatus, detail string) view.StripStep {
		return view.StripStep{Name: name, Status: status, Detail: detail}
	}
	running := q(view.StripProgress, 2, "",
		st("denon.power on", view.StepDone, ""), st("denon.input SAT/CBL", view.StepChecking, ""),
		st("cec.on projector", view.StepChecking, "warming"), st("wait cec.adapter ready", view.StepDone, ""),
		st("ir.send sky power", view.StepUnchecked, ""), st("wait cec.power sky on", view.StepSent, ""),
		st("if denon.input not SAT/CBL", view.StepPending, ""))
	done := q(view.StripProgress, 5, "",
		st("denon.power on", view.StepDone, ""), st("denon.input SAT/CBL", view.StepDone, ""),
		st("cec.on projector", view.StepDone, ""), st("ir.send sky power", view.StepUnchecked, ""),
		st("wait cec.power sky on", view.StepDone, ""), st("if cec.power sky not on", view.StepDone, ""))
	failed := q(view.StripError, 3, "projector is still standby after 1m0s; want on",
		st("denon.power on", view.StepDone, ""), st("denon.input SAT/CBL", view.StepDone, ""),
		st("cec.on projector", view.StepFailed, ""), st("wait cec.power sky on", view.StepDone, ""),
		st("ir.send sky back", view.StepSkipped, ""))
	collapsed := q(view.StripProgress, 6, "",
		st("4 done", view.StepDone, ""), st("cec.on bluray", view.StepDone, ""), st("cec.on projector", view.StepChecking, "warming"),
		st("denon.input BD", view.StepRunning, ""), st("step 9", view.StepPending, ""), st("step 10", view.StepPending, ""),
		st("step 11", view.StepPending, ""), st("+2 more", view.StepPending, ""))
	collapsed.Strip.Total = 13
	return []goldenPanel{
		{"queue-running", running},
		{"queue-done", done},
		{"queue-failed", failed},
		{"queue-collapsed", collapsed},
	}
}

func TestWorkQueueIsTheGolden(t *testing.T) {
	r := Renderer{M: measurer(t)}
	checkPanelGoldens(t, "blocks", queueCases(), func(p view.Panel) string { return r.Strip(p.Strip) })
}
