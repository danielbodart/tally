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
	ctl := func(name, pos string) view.Block {
		return view.Block{Kind: view.BlockControls, Span: 2, Caption: "Blu-ray", Label: name, Pos: pos}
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
	list := view.Big{Kind: view.BigList, Count: 8, Left: 1}
	names := [][2]string{{"DVD", "PlayStation"}, {"BD", "Blu-ray"}, {"GAME", "Switch"}, {"MPLAY", "Google TV"}, {"TV", "TV Audio"},
		{"AUX1", "AUX1"}, {"AUX2", "PC"}, {"CD", "CD"}}
	for i, n := range names {
		list.Tiles[i] = view.Tile{Caption: n[0], Name: n[1]}
	}
	list.Tiles[1].Now, list.Tiles[1].Live = true, true
	list.Tiles[7].Selected = true
	wrap := list
	wrap.Tiles = [view.Units]view.Tile{}
	for i := range 7 {
		wrap.Tiles[i] = list.Tiles[i+1]
		wrap.Tiles[i].Selected = false
	}
	wrap.Tiles[7] = view.Tile{Caption: "SAT/CBL", Name: "Sky", Seam: true, Selected: true}
	wrap.Tiles[0].Now = true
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
					check(tl.Name, r.tile(float64(i*view.UnitWidth), tl), i/2 == part || tl.Seam && i%2 == 0 && i/2 == part+1)
				}
			}
		}
	}
}
