package config

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/theme"
)

// The optional "theme" object: the sizes, spaces and weights of the key
// faces and the LCD panels. An absent field keeps the value of
// theme.Defaults(). The checks go in the order of the fields below: first
// the unknown fields of an object, then each field, then the checks that
// the parts fit.

// sizeField is a number field of the theme, with its bounds.
type sizeField struct {
	name     string
	min, max float64
	value    func(*theme.Layout) *float64
}

var keyFields = []sizeField{
	{"iconSize", 8, 100, func(l *theme.Layout) *float64 { return &l.Key.Icon }},
	{"labelSize", 8, 40, func(l *theme.Layout) *float64 { return &l.Key.Label }},
	{"minLabelSize", 6, 40, func(l *theme.Layout) *float64 { return &l.Key.MinLabel }},
	{"subSize", 6, 40, func(l *theme.Layout) *float64 { return &l.Key.Sub }},
	{"strokeWidth", 0.5, 6, func(l *theme.Layout) *float64 { return &l.Key.StrokeWidth }},
	{"padding", 0, 30, func(l *theme.Layout) *float64 { return &l.Key.Padding }},
	{"iconToLabel", 0, 40, func(l *theme.Layout) *float64 { return &l.Key.IconToLabel }},
	{"labelToSub", 0, 40, func(l *theme.Layout) *float64 { return &l.Key.LabelToSub }},
	{"linePitch", 0.8, 2, func(l *theme.Layout) *float64 { return &l.Key.LinePitch }},
	{"cornerRadius", 0, 30, func(l *theme.Layout) *float64 { return &l.Key.Radius }},
}

var panelFields = []sizeField{
	{"padX", 0, 40, func(l *theme.Layout) *float64 { return &l.Panel.PadX }},
	{"padY", 0, 30, func(l *theme.Layout) *float64 { return &l.Panel.PadY }},
	{"captionSize", 6, 30, func(l *theme.Layout) *float64 { return &l.Panel.Caption }},
	{"bigSize", 8, 60, func(l *theme.Layout) *float64 { return &l.Panel.Big }},
	{"valueSize", 8, 50, func(l *theme.Layout) *float64 { return &l.Panel.Value }},
	{"barHeight", 1, 20, func(l *theme.Layout) *float64 { return &l.Panel.Bar }},
	{"markerSize", 2, 40, func(l *theme.Layout) *float64 { return &l.Panel.Marker }},
}

var nowFields = []sizeField{
	{"padX", 0, 40, func(l *theme.Layout) *float64 { return &l.Panel.Now.PadX }},
	{"titleSize", 8, 40, func(l *theme.Layout) *float64 { return &l.Panel.Now.Title }},
	{"artistSize", 6, 40, func(l *theme.Layout) *float64 { return &l.Panel.Now.Artist }},
	{"tagSize", 6, 30, func(l *theme.Layout) *float64 { return &l.Panel.Now.Tag }},
	{"barHeight", 1, 20, func(l *theme.Layout) *float64 { return &l.Panel.Now.Bar }},
}

func names(fields []sizeField, extra ...string) []string {
	out := make([]string, 0, len(fields)+len(extra))
	for _, f := range fields {
		out = append(out, f.name)
	}
	return append(out, extra...)
}

func sizes(o *object, path string, fields []sizeField, l *theme.Layout) {
	for _, f := range fields {
		if v := o.get(f.name); v != undefined {
			*f.value(l) = num(v, path+"."+f.name, f.min, f.max)
		}
	}
}

func weight(v any, path string, dst *int) {
	if v == undefined {
		return
	}
	n, ok := v.(float64)
	if ok {
		for _, w := range theme.Weights {
			if n == float64(w) {
				*dst = w
				return
			}
		}
	}
	all := make([]string, len(theme.Weights))
	for i, w := range theme.Weights {
		all[i] = itoa(w)
	}
	fail(path, "must be "+strings.Join(all[:len(all)-1], ", ")+" or "+all[len(all)-1]+": the fonts have only these weights")
}

func layout(v any, path string) theme.Layout {
	l := theme.Defaults()
	if v == undefined {
		return l
	}
	o := obj(v, path, "key", "panel")
	if kv := o.get("key"); kv != undefined {
		kp := path + ".key"
		ko := obj(kv, kp, names(keyFields, "labelWeight", "subWeight")...)
		sizes(ko, kp, keyFields, &l)
		weight(ko.get("labelWeight"), kp+".labelWeight", &l.Key.LabelWeight)
		weight(ko.get("subWeight"), kp+".subWeight", &l.Key.SubWeight)
		keyFits(l.Key, kp)
	}
	if pv := o.get("panel"); pv != undefined {
		pp := path + ".panel"
		po := obj(pv, pp, names(panelFields, "nowPlaying")...)
		sizes(po, pp, panelFields, &l)
		if nv := po.get("nowPlaying"); nv != undefined {
			np := pp + ".nowPlaying"
			sizes(obj(nv, np, names(nowFields)...), np, nowFields, &l)
		}
		panelFits(l.Panel, pp)
	}
	return l
}

// px writes a length for a message, to 0.01 px.
func px(v float64) string { return jsfmt.String(jsfmt.RoundTo(v, 100)) + " px" }

// capOf is the height of a capital letter: Barlow's caps are 0.7 em.
func capOf(size float64) float64 { return theme.Key.CapHeightRatio * size }

// keyFits checks that the largest content fits in the face: the
// smallest icon that two lines leave, two lines of label at the largest
// size, and a state word.
func keyFits(k theme.KeyLayout, path string) {
	if k.MinLabel > k.Label {
		fail(path, "minLabelSize ("+jsfmt.String(k.MinLabel)+") must not be more than labelSize ("+jsfmt.String(k.Label)+")")
	}
	size := float64(theme.Key.Size)
	room := size - 2*k.Padding
	inside := "the face has " + px(room) + " inside the padding (" + itoa(theme.Key.Size) + " − 2 × " + jsfmt.String(k.Padding) + ")"
	if k.Icon > room {
		fail(path, "iconSize "+jsfmt.String(k.Icon)+" does not fit: "+inside)
	}
	need := math.Min(24, k.Icon) + k.IconToLabel + capOf(k.Label) + k.Label*k.LinePitch + k.LabelToSub + capOf(math.Min(k.Sub, k.Label))
	if need > room {
		fail(path, "does not fit: an icon, two lines of label and a state word need "+px(need)+", but "+inside)
	}
}

// gap is the least space between two parts of a panel.
const gap = 2.0

// panelFits checks that the parts of each panel do not overlap and stay
// in the panel. The fixed spaces are those of the renderer.
func panelFits(p theme.PanelLayout, path string) {
	h := float64(theme.LCD.Height)
	overlap := func(panel, top string, ends float64, bottom string, starts float64) {
		if ends+gap > starts {
			fail(path, "the "+panel+" panel does not fit: its "+top+" ends at "+px(ends)+", but its "+bottom+" starts at "+px(starts)+
				"; it needs "+px(gap)+" between them")
		}
	}
	below := func(panel, part string, ends float64) {
		if ends > h {
			fail(path, "the "+panel+" panel does not fit: its "+part+" ends at "+px(ends)+", below the panel ("+px(h)+")")
		}
	}
	above := func(panel, part string, starts float64) {
		if starts < 0 {
			fail(path, "the "+panel+" panel does not fit: its "+part+" starts at "+px(starts)+", above the panel")
		}
	}
	barY := h - p.PadY - p.Bar

	// The level panel: the caption and the figure on one baseline, then
	// the bar with the badge centred on it.
	bigBase := p.PadY + 4 + capOf(p.Big)
	above("level", "caption", bigBase-capOf(p.Caption))
	badgeTop := barY + p.Bar/2 - capOf(p.Caption)/2
	overlap("level", "text", bigBase, "bar", math.Min(barY, badgeTop))
	below("level", "badge", barY+p.Bar/2+capOf(p.Caption)/2)

	// The balance panel: the captions, the figures, then the bar with
	// the centre line and the marker.
	valueBase := p.PadY + 4 + capOf(p.Caption) + 6 + capOf(p.Value)
	overlap("balance", "text", valueBase, "bar", math.Min(barY-4, barY+p.Bar/2-p.Marker/2))
	below("balance", "bar", math.Max(barY+p.Bar+4, barY+p.Bar/2+p.Marker/2))

	// The now-playing panel: the source and the tag, the title, the
	// artist, then the progress bar.
	n := p.Now
	capBase := p.PadY + 2 + capOf(p.Caption)
	tagTop := capBase - capOf(p.Caption)/2 - (capOf(n.Tag)+8)/2
	above("now-playing", "tag", tagTop)
	titleBase := capBase + 9 + capOf(n.Title) + 1
	artistBase := titleBase + 6 + capOf(n.Artist) + 1
	overlap("now-playing", "text", artistBase, "bar", h-p.PadY-n.Bar)

	// The panels of `tally calibrate`: a caption and a figure, and a
	// caption at the bottom.
	overlap("calibrate", "figure", bigBase, "caption", h-p.PadY-capOf(p.Caption))
}
