package config

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
)

// The optional "theme" object: the sizes, spaces and weights of the key
// faces and the LCD panels, and their main colours. An absent field keeps the value of the base
// layout (theme.Defaults() for a config). The checks go in this order:
// first the unknown fields of an object, then a short form that is set
// with one of its long forms, then the short forms, then each field in
// the order of the tables below, then the checks that the parts fit.

// ThemeField is one value of the theme object. The configuration mode
// uses the same table as the checks, so the two cannot drift apart.
type ThemeField struct {
	// Section is "key", "panel", "nowPlaying", "blink" or "gestures":
	// the object of the field.
	Section string
	// Name is the field name in the config.
	Name string
	// Label is the name that the configuration mode shows.
	Label string
	// Min and Max are the bounds. Step is the change of one dial tick in
	// the configuration mode. Unit is "px", "em", "ms" or "".
	Min, Max, Step float64
	Unit           string
	// Weight tells that the value is a font weight: one of theme.Weights().
	Weight bool

	size   func(*theme.Layout) *float64
	weight func(*theme.Layout) *int
}

// Get gives the value of the field in a layout.
func (f ThemeField) Get(l *theme.Layout) float64 {
	if f.Weight {
		return float64(*f.weight(l))
	}
	return *f.size(l)
}

// Set changes the value of the field in a layout. It does not check it.
func (f ThemeField) Set(l *theme.Layout, v float64) {
	if f.Weight {
		*f.weight(l) = int(v)
		return
	}
	*f.size(l) = v
}

func size(name, label string, min, max, step float64, unit string, v func(*theme.Layout) *float64) ThemeField {
	return ThemeField{Name: name, Label: label, Min: min, Max: max, Step: step, Unit: unit, size: v}
}

func weightField(name, label string, v func(*theme.Layout) *int) ThemeField {
	return ThemeField{Name: name, Label: label, Min: float64(theme.Weights()[0]), Max: float64(theme.Weights()[len(theme.Weights())-1]),
		Step: 100, Weight: true, weight: v}
}

func section(s string, fields ...ThemeField) []ThemeField {
	for i := range fields {
		fields[i].Section = s
	}
	return fields
}

var keyFields = section("key",
	size("iconSize", "Icon size", 8, 100, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.Icon }),
	size("minIconSize", "Min icon", 8, 100, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.MinIcon }),
	size("iconAloneSize", "Icon alone", 8, 100, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.IconAlone }),
	size("labelSize", "Label size", 8, 40, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Key.Label }),
	size("minLabelSize", "Min label", 6, 40, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Key.MinLabel }),
	size("subSize", "Sub size", 6, 40, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Key.Sub }),
	size("strokeWidth", "Stroke", 0.5, 6, 0.25, "", func(l *theme.Layout) *float64 { return &l.Key.StrokeWidth }),
	size("padX", "Pad X", 0, 30, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.PadX }),
	size("padY", "Pad Y", 0, 30, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.PadY }),
	size("iconToLabel", "Icon to label", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.IconToLabel }),
	size("labelToSub", "Label to sub", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.LabelToSub }),
	size("linePitch", "Line pitch", 0.8, 2, 0.05, "em", func(l *theme.Layout) *float64 { return &l.Key.LinePitch }),
	size("letterSpacing", "Letter spacing", 0, 0.3, 0.01, "em", func(l *theme.Layout) *float64 { return &l.Key.LetterSpacing }),
	size("cornerRadius", "Corners", 0, 30, 1, "px", func(l *theme.Layout) *float64 { return &l.Key.Radius }),
	size("borderWidth", "Border", 1, 10, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Key.Border }),
	weightField("labelWeight", "Label weight", func(l *theme.Layout) *int { return &l.Key.LabelWeight }),
	weightField("subWeight", "Sub weight", func(l *theme.Layout) *int { return &l.Key.SubWeight }),
)

var panelFields = section("panel",
	size("padTop", "Pad top", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.PadTop }),
	size("padRight", "Pad right", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.PadRight }),
	size("padBottom", "Pad bottom", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.PadBottom }),
	size("padLeft", "Pad left", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.PadLeft }),
	size("captionSize", "Caption", 6, 30, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Panel.Caption }),
	weightField("captionWeight", "Caption weight", func(l *theme.Layout) *int { return &l.Panel.CaptionWeight }),
	size("captionSpacing", "Caption spacing", 0, 0.3, 0.01, "em", func(l *theme.Layout) *float64 { return &l.Panel.CaptionSpacing }),
	size("bigSize", "Big value", 8, 60, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Big }),
	size("valueSize", "Value", 8, 50, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Value }),
	weightField("figureWeight", "Figure weight", func(l *theme.Layout) *int { return &l.Panel.FigureWeight }),
	size("captionToValue", "Caption to value", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.CaptionToValue }),
	size("badgeGap", "Badge gap", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.BadgeGap }),
	size("barHeight", "Bar height", 1, 20, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Bar }),
	size("markerSize", "Marker", 2, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Marker }),
	size("tickWidth", "Tick width", 0, 10, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.TickWidth }),
	size("tickOverhang", "Tick overhang", 0, 20, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.TickOverhang }),
)

var nowFields = section("nowPlaying",
	size("padTop", "Pad top", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.PadTop }),
	size("padRight", "Pad right", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.PadRight }),
	size("padBottom", "Pad bottom", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.PadBottom }),
	size("padLeft", "Pad left", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.PadLeft }),
	size("titleSize", "Title", 8, 40, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.Title }),
	weightField("titleWeight", "Title weight", func(l *theme.Layout) *int { return &l.Panel.Now.TitleWeight }),
	size("artistSize", "Artist", 6, 40, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.Artist }),
	weightField("artistWeight", "Artist weight", func(l *theme.Layout) *int { return &l.Panel.Now.ArtistWeight }),
	size("captionToTitle", "Source to title", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.CaptionToTitle }),
	size("titleToArtist", "Title to artist", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.TitleToArtist }),
	size("tagSize", "Tag", 6, 30, 0.5, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.Tag }),
	weightField("tagWeight", "Tag weight", func(l *theme.Layout) *int { return &l.Panel.Now.TagWeight }),
	size("tagPadX", "Tag pad X", 0, 20, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.TagPadX }),
	size("tagPadY", "Tag pad Y", 0, 20, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.TagPadY }),
	size("tagRadius", "Tag corners", 0, 20, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.TagRadius }),
	size("tagGap", "Tag gap", 0, 40, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.TagGap }),
	size("barHeight", "Bar height", 1, 20, 1, "px", func(l *theme.Layout) *float64 { return &l.Panel.Now.Bar }),
)

// blinkFields are the rate of the blinking states, in milliseconds.
var blinkFields = section("blink",
	size("on", "On time", 100, 2000, 50, "ms", func(l *theme.Layout) *float64 { return &l.Blink.On }),
	size("off", "Off time", 100, 2000, 50, "ms", func(l *theme.Layout) *float64 { return &l.Blink.Off }),
)

// gestureFields are the times of the key gestures, in milliseconds.
var gestureFields = section("gestures",
	size("longPress", "Long press", 200, 2000, 50, "ms", func(l *theme.Layout) *float64 { return &l.Gestures.LongPress }),
	size("doubleTap", "Double tap", 100, 1000, 10, "ms", func(l *theme.Layout) *float64 { return &l.Gestures.DoubleTap }),
	size("holdFrom", "Ring from", 0, 1950, 50, "ms", func(l *theme.Layout) *float64 { return &l.Gestures.HoldFrom }),
)

// listFields are the times of a list dial, in milliseconds.
var listFields = section("list",
	size("idleMs", "Cursor idle", 500, 60000, 500, "ms", func(l *theme.Layout) *float64 { return &l.List.Idle }),
)

// stripFields are the times of the strip, in milliseconds. Its two
// switches, errors and progress, are not numbers: see stripSwitches.
var stripFields = section("strip",
	size("holdMs", "Hold time", 500, 60000, 500, "ms", func(l *theme.Layout) *float64 { return &l.Strip.HoldFor }),
	size("failMs", "Failure time", 5000, 600000, 5000, "ms", func(l *theme.Layout) *float64 { return &l.Strip.FailFor }),
)

// stripSwitches are the on and off values of the strip.
var stripSwitches = []struct {
	name string
	get  func(*theme.Layout) *bool
}{
	{"errors", func(l *theme.Layout) *bool { return &l.Strip.Errors }},
	{"progress", func(l *theme.Layout) *bool { return &l.Strip.Progress }},
}

// ThemeFields gives every value of the theme object: the key fields,
// then the panel fields, then the now-playing fields, then the blink
// fields, then the gesture fields, then the list and strip fields, each
// in the order of the README. The configuration mode shows the sections
// up to the gestures.
func ThemeFields() []ThemeField {
	out := make([]ThemeField, 0, len(keyFields)+len(panelFields)+len(nowFields)+len(blinkFields)+len(gestureFields)+
		len(listFields)+len(stripFields))
	out = append(out, keyFields...)
	out = append(out, panelFields...)
	out = append(out, nowFields...)
	out = append(out, blinkFields...)
	out = append(out, gestureFields...)
	out = append(out, listFields...)
	return append(out, stripFields...)
}

// shortForm is a field that sets two long forms to one value, as a
// short form does in CSS.
type shortForm struct {
	name     string
	long     [2]string
	min, max float64
}

var (
	keyShort   = []shortForm{{name: "padding", long: [2]string{"padX", "padY"}, min: 0, max: 30}}
	panelShort = []shortForm{
		{name: "padX", long: [2]string{"padLeft", "padRight"}, min: 0, max: 40},
		{name: "padY", long: [2]string{"padTop", "padBottom"}, min: 0, max: 40},
	}
)

func names(fields []ThemeField, short []shortForm, extra ...string) []string {
	out := make([]string, 0, len(fields)+len(short)+len(extra))
	for _, f := range fields {
		out = append(out, f.Name)
	}
	for _, s := range short {
		out = append(out, s.name)
	}
	return append(out, extra...)
}

func field(fields []ThemeField, name string) ThemeField {
	for _, f := range fields {
		if f.Name == name {
			return f
		}
	}
	panic("config: no theme field " + name)
}

// values reads the fields of one theme object into l. A short form is
// read first; it cannot be set with one of its long forms.
func values(o *jsonx.Object, path string, fields []ThemeField, short []shortForm, l *theme.Layout) {
	for _, s := range short {
		if !o.Has(s.name) {
			continue
		}
		for _, long := range s.long {
			if o.Has(long) {
				jsonx.Fail(path+"."+long, "cannot be set with "+s.name+": "+s.name+" sets "+s.long[0]+" and "+s.long[1]+"; use one or the other")
			}
		}
	}
	for _, s := range short {
		if v := o.Get(s.name); jsonx.Defined(v) {
			n := jsonx.Num(v, path+"."+s.name, s.min, s.max)
			for _, long := range s.long {
				field(fields, long).Set(l, n)
			}
		}
	}
	for _, f := range fields {
		v := o.Get(f.Name)
		if !jsonx.Defined(v) {
			continue
		}
		if f.Weight {
			weight(v, path+"."+f.Name, f.weight(l))
			continue
		}
		f.Set(l, jsonx.Num(v, path+"."+f.Name, f.Min, f.Max))
	}
}

func weight(v any, path string, dst *int) {
	n, ok := v.(float64)
	if ok {
		for _, w := range theme.Weights() {
			if n == float64(w) {
				*dst = w
				return
			}
		}
	}
	all := make([]string, len(theme.Weights()))
	for i, w := range theme.Weights() {
		all[i] = itoa(w)
	}
	jsonx.Fail(path, "must be "+strings.Join(all[:len(all)-1], ", ")+" or "+all[len(all)-1]+": the fonts have only these weights")
}

// layout reads a theme object on top of base.
func layout(v any, path string, base theme.Layout) theme.Layout {
	l := base
	if !jsonx.Defined(v) {
		return l
	}
	o := jsonx.Obj(v, path, "preset", "key", "panel", "blink", "gestures", "list", "strip", "colors")
	// The preset first: the colours and the live style are stored as
	// changes to it.
	if pv := o.Get("preset"); jsonx.Defined(pv) {
		l.Colors.Preset = preset(pv, path+".preset")
	}
	if kv := o.Get("key"); jsonx.Defined(kv) {
		kp := path + ".key"
		ko := jsonx.Obj(kv, kp, names(keyFields, keyShort, "liveStyle", "onStyle", "liveDot")...)
		values(ko, kp, keyFields, keyShort, &l)
		if sv := ko.Get("liveStyle"); jsonx.Defined(sv) {
			l.SetLiveStyle(oneOf(sv, kp+".liveStyle", theme.LiveStyles()))
		}
		if sv := ko.Get("onStyle"); jsonx.Defined(sv) {
			l.SetOnStyle(oneOf(sv, kp+".onStyle", theme.OnStyles()))
		}
		if dv := ko.Get("liveDot"); jsonx.Defined(dv) {
			l.Key.LiveDot = jsonx.Bool(dv, kp+".liveDot")
		}
		keyFits(l.Key, kp)
	}
	if pv := o.Get("panel"); jsonx.Defined(pv) {
		pp := path + ".panel"
		po := jsonx.Obj(pv, pp, names(panelFields, panelShort, "nowPlaying")...)
		values(po, pp, panelFields, panelShort, &l)
		if nv := po.Get("nowPlaying"); jsonx.Defined(nv) {
			np := pp + ".nowPlaying"
			values(jsonx.Obj(nv, np, names(nowFields, panelShort)...), np, nowFields, panelShort, &l)
		}
		panelFits(l.Panel, pp)
	}
	if bv := o.Get("blink"); jsonx.Defined(bv) {
		bp := path + ".blink"
		values(jsonx.Obj(bv, bp, names(blinkFields, nil)...), bp, blinkFields, nil, &l)
	}
	if gv := o.Get("gestures"); jsonx.Defined(gv) {
		gp := path + ".gestures"
		values(jsonx.Obj(gv, gp, names(gestureFields, nil)...), gp, gestureFields, nil, &l)
		gesturesFit(l.Gestures, gp)
	}
	if lv := o.Get("list"); jsonx.Defined(lv) {
		lp := path + ".list"
		values(jsonx.Obj(lv, lp, names(listFields, nil)...), lp, listFields, nil, &l)
	}
	if sv := o.Get("strip"); jsonx.Defined(sv) {
		sp := path + ".strip"
		extra := make([]string, len(stripSwitches))
		for i, w := range stripSwitches {
			extra[i] = w.name
		}
		if raw, ok := sv.(*jsonx.Object); ok && raw.Has("errorMs") {
			jsonx.Fail(sp+".errorMs", `removed; the steps of a failed press stay until a new press`)
		}
		so := jsonx.Obj(sv, sp, names(stripFields, nil, extra...)...)
		for _, w := range stripSwitches {
			if b := so.Get(w.name); jsonx.Defined(b) {
				*w.get(&l) = jsonx.Bool(b, sp+"."+w.name)
			}
		}
		values(so, sp, stripFields, nil, &l)
	}
	if cv := o.Get("colors"); jsonx.Defined(cv) {
		colors(cv, path+".colors", &l.Colors)
	}
	return l
}

// preset reads the name of a preset. It gives "" for the default
// preset, native.
func preset(v any, path string) string {
	name := jsonx.Str(v, path)
	if _, ok := theme.PresetOf(name); !ok || name == "" {
		jsonx.Fail(path, `unknown preset "`+name+`"; known: `+strings.Join(theme.PresetNames(), ", "))
	}
	if name == theme.PresetNames()[0] {
		return ""
	}
	return name
}

// oneOf reads a string that must be one of all.
func oneOf(v any, path string, all []string) string {
	s := jsonx.Str(v, path)
	for _, w := range all {
		if s == w {
			return s
		}
	}
	jsonx.Fail(path, `must be "`+strings.Join(all[:len(all)-1], `", "`)+`" or "`+all[len(all)-1]+`"`)
	return ""
}

// gesturesFit checks that the ring of a hold starts before the long
// press acts.
func gesturesFit(g theme.GestureLayout, path string) {
	if g.HoldFrom >= g.LongPress {
		jsonx.FailShort(path+".holdFrom", jsfmt.String(g.HoldFrom)+" is not shorter than longPress ("+jsfmt.String(g.LongPress)+
			"): the ring must start before the long press acts", "ring starts too late")
	}
}

// colors reads the theme.colors object: a main colour for each name of
// theme.ColorFields(), as "#RRGGBB".
func colors(v any, path string, c *theme.Colors) {
	fields := theme.ColorFields()
	all := make([]string, len(fields))
	for i, f := range fields {
		all[i] = f.Name
	}
	if o, ok := v.(*jsonx.Object); ok && o.Has("pending") {
		jsonx.Fail(path+".pending", `moved; use "`+theme.RunningTone+`"`)
	}
	o := jsonx.Obj(v, path, all...)
	for _, f := range fields {
		if cv := o.Get(f.Name); jsonx.Defined(cv) {
			f.Set(c, colour(cv, path+"."+f.Name))
		}
	}
}

// CheckLayout checks that the parts of a layout fit, with the checks of
// the theme object. It does not check the bounds of each field. The
// error is an *Error; its Short is a reason short enough for a panel.
func CheckLayout(l theme.Layout) (err error) {
	defer jsonx.Catch(&err)
	keyFits(l.Key, "theme.key")
	panelFits(l.Panel, "theme.panel")
	gesturesFit(l.Gestures, "theme.gestures")
	return nil
}

// px writes a length for a message, to 0.01 px.
func px(v float64) string { return jsfmt.String(jsfmt.RoundTo(v, 100)) + " px" }

// capOf is the height of a capital letter: Barlow's caps are 0.7 em.
func capOf(size float64) float64 { return theme.CapHeightRatio * size }

// keyFits checks that the largest content fits in the face: the
// smallest icon that two lines leave, two lines of label at the largest
// size, and a state word.
func keyFits(k theme.KeyLayout, path string) {
	if k.MinLabel > k.Label {
		jsonx.FailShort(path, "minLabelSize ("+jsfmt.String(k.MinLabel)+") must not be more than labelSize ("+jsfmt.String(k.Label)+")",
			"min label above label size")
	}
	size := float64(theme.KeySize)
	wide := size - 2*k.PadX
	if k.Icon > wide {
		jsonx.FailShort(path, "iconSize "+jsfmt.String(k.Icon)+" does not fit: the face is "+px(wide)+" wide inside padX ("+
			itoa(theme.KeySize)+" − 2 × "+jsfmt.String(k.PadX)+")", "icon wider than the face")
	}
	room := size - 2*k.PadY
	inside := "the face is " + px(room) + " high inside padY (" + itoa(theme.KeySize) + " − 2 × " + jsfmt.String(k.PadY) + ")"
	if k.Icon > room {
		jsonx.FailShort(path, "iconSize "+jsfmt.String(k.Icon)+" does not fit: "+inside, "icon taller than the face")
	}
	need := math.Min(k.MinIcon, k.Icon) + k.IconToLabel + capOf(k.Label) + k.Label*k.LinePitch + k.LabelToSub + capOf(math.Min(k.Sub, k.Label))
	if need > room {
		jsonx.FailShort(path, "does not fit: an icon, two lines of label and a state word need "+px(need)+", but "+inside,
			"key content too tall")
	}
	if alone := k.IconAlone + k.IconToLabel + capOf(math.Min(k.Sub, k.Label)); k.IconAlone > k.Icon && alone > math.Min(room, wide) {
		jsonx.FailShort(path, "iconAloneSize "+jsfmt.String(k.IconAlone)+" does not fit: an icon alone, iconToLabel and a state word need "+
			px(alone)+", but "+inside, "icon alone too large")
	}
}

// gap is the least space between two parts of a panel.
const gap = 2.0

// panelFits checks that the parts of each panel do not overlap and stay
// in the panel.
func panelFits(p theme.PanelLayout, path string) {
	h := float64(theme.LCD().Height)
	overlap := func(panel, top string, ends float64, bottom string, starts float64) {
		if ends+gap > starts {
			jsonx.FailShort(path, "the "+panel+" panel does not fit: its "+top+" ends at "+px(ends)+", but its "+bottom+" starts at "+px(starts)+
				"; it needs "+px(gap)+" between them", panel+": "+top+" hits "+bottom)
		}
	}
	below := func(panel, part string, ends float64) {
		if ends > h {
			jsonx.FailShort(path, "the "+panel+" panel does not fit: its "+part+" ends at "+px(ends)+", below the panel ("+px(h)+")",
				panel+": "+part+" off the bottom")
		}
	}
	above := func(panel, part string, starts float64) {
		if starts < 0 {
			jsonx.FailShort(path, "the "+panel+" panel does not fit: its "+part+" starts at "+px(starts)+", above the panel",
				panel+": "+part+" off the top")
		}
	}
	barY := h - p.PadBottom - p.Bar

	// The level panel: the caption and the figure on one baseline, then
	// the bar with the badge centred on it.
	bigBase := p.PadTop + capOf(p.Big)
	above("level", "caption", bigBase-capOf(p.Caption))
	badgeTop := barY + p.Bar/2 - capOf(p.Caption)/2
	overlap("level", "text", bigBase, "bar", math.Min(barY, badgeTop))
	below("level", "badge", barY+p.Bar/2+capOf(p.Caption)/2)

	// The balance panel: the captions, the figures, then the bar with
	// the centre line and the marker.
	valueBase := p.PadTop + capOf(p.Caption) + p.CaptionToValue + capOf(p.Value)
	overlap("balance", "text", valueBase, "bar", math.Min(barY-p.TickOverhang, barY+p.Bar/2-p.Marker/2))
	below("balance", "bar", math.Max(barY+p.Bar+p.TickOverhang, barY+p.Bar/2+p.Marker/2))

	// The now-playing panel: the source and the tag, the title, the
	// artist, then the progress bar.
	n := p.Now
	capBase := n.PadTop + capOf(p.Caption)
	tagTop := capBase - capOf(p.Caption)/2 - (capOf(n.Tag)+2*n.TagPadY)/2
	above("now-playing", "tag", tagTop)
	titleBase := capBase + n.CaptionToTitle + capOf(n.Title)
	artistBase := titleBase + n.TitleToArtist + capOf(n.Artist)
	overlap("now-playing", "text", artistBase, "bar", h-n.PadBottom-n.Bar)

	// The panels of `tally calibrate` are not checked. Only that tool shows
	// them, so they must not limit the panels that the deck shows each day.
}
