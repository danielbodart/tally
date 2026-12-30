package render

import (
	"math"
	"sort"
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// fitLabelIn gives the label (upper case) in at most two lines that fit
// maxWidth, and the size that makes them fit. It tries one line, then
// every split into two lines, the most even first, at sizes from k.Label
// down to k.MinLabel in steps of 0.5. If none fits, it takes the last
// candidate at the size that makes its widest line fit.
func fitLabelIn(m Measurer, k theme.KeyLayout, label string, maxWidth float64) (lines []string, size float64) {
	base, weight, ls := k.Label, k.LabelWeight, k.LetterSpacing
	minLabel := k.MinLabel
	width := func(s string, size float64) float64 { return m.Width(s, size, weight, ls) }
	words := strings.FieldsFunc(label, jsfmt.IsSpace)
	candidates := [][]string{{strings.Join(words, " ")}}
	// Two lines: every split point, the most even first. The sort is
	// stable, as JavaScript's is.
	var splits [][]string
	for i := 1; i < len(words); i++ {
		splits = append(splits, []string{strings.Join(words[:i], " "), strings.Join(words[i:], " ")})
	}
	// JavaScript does not call the compare function for one split, so
	// that width is not measured.
	diff := make([]float64, len(splits))
	if len(splits) > 1 {
		for i, s := range splits {
			diff[i] = math.Abs(width(s[0], base) - width(s[1], base))
		}
	}
	order := make([]int, len(splits))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return diff[order[a]] < diff[order[b]] })
	for _, i := range order {
		candidates = append(candidates, splits[i])
	}
	// base - i*0.5, not a sum, so no error adds up over the steps.
	for i := 0; base-float64(i)*0.5 >= minLabel; i++ {
		size := base - float64(i)*0.5
		for _, c := range candidates {
			fits := true
			for _, l := range c {
				if width(l, size) > maxWidth {
					fits = false
					break
				}
			}
			if fits {
				return c, size
			}
		}
	}
	lines = candidates[len(candidates)-1]
	widest := math.Inf(-1)
	for _, l := range lines {
		widest = math.Max(widest, width(l, minLabel))
	}
	return lines, minLabel * maxWidth / widest
}

// iconSVG draws an icon in the box of size at x, y. A PNG icon shows as
// it is. A path icon shows in color: its grid fits the box, in the
// centre, and the stroke width stays in units of the 24-unit grid.
func iconSVG(icon theme.Icon, x, y, size, strokeWidth float64, color string) string {
	if icon.Image != "" {
		return `<image href="` + esc(icon.Image) + `" x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) +
			`" width="` + jsfmt.N(size) + `" height="` + jsfmt.N(size) + `"/>`
	}
	s := size / 24
	if icon.ViewBox != ([4]float64{}) {
		minX, minY, w, h := icon.ViewBox[0], icon.ViewBox[1], icon.ViewBox[2], icon.ViewBox[3]
		grid := math.Max(w, h)
		s = size / grid
		strokeWidth *= grid / 24
		x += (size-w*s)/2 - minX*s
		y += (size-h*s)/2 - minY*s
	}
	fill := "none"
	if icon.Filled {
		fill = color
	}
	stroke := ""
	if icon.D != "" {
		stroke = `<path d="` + esc(icon.D) + `" fill="` + fill + `" stroke="` + color + `" stroke-width="` + jsfmt.String(strokeWidth) +
			`" stroke-linecap="round" stroke-linejoin="round"/>`
	}
	solid := ""
	if icon.Solid != "" {
		for _, d := range strings.Split(icon.Solid, "\n") {
			solid += `<path d="` + esc(d) + `" fill="` + color + `" stroke="none"/>`
		}
	}
	return `<g transform="translate(` + jsfmt.N(x) + ` ` + jsfmt.N(y) + `) scale(` + jsfmt.String(jsfmt.RoundTo(s, 10000)) + `)">` +
		stroke + solid + `</g>`
}

// FaceSize gives the size in pixels of a face in the key area given.
func FaceSize(a view.KeyArea) int { return theme.KeySize - 2*a.Inset }

// keyImageSVG puts a face of FaceSize(area) into the black key image the
// deck gets. The zero area gives the face as it is.
func keyImageSVG(faceSVG string, a view.KeyArea) string {
	if a == (view.KeyArea{}) {
		return faceSVG
	}
	size := num(FaceSize(a))
	k := num(theme.KeySize)
	return svg(k, k, `<rect width="`+k+`" height="`+k+`" fill="`+theme.KeyOutside+`"/>`+
		`<svg x="`+num(a.Inset+a.X)+`" y="`+num(a.Inset+a.Y)+`" width="`+size+`" height="`+size+`" viewBox="0 0 `+size+` `+size+`">`+inner(faceSVG)+`</svg>`)
}

func blankKeySVG() string {
	k := num(theme.KeySize)
	return svg(k, k, `<rect width="`+k+`" height="`+k+`" fill="`+theme.KeyOutside+`"/>`)
}

// calibrationBands are the colours of the 2 px bands from each edge of
// the calibration pattern.
var calibrationBands = [...]string{"#FF0000", "#FF8000", "#FFFF00", "#00FF00", "#0060FF", "#FFFFFF"}

// calibrationSVG is the calibration pattern at a face size: bands from
// each edge, dark grey inside and a 2 px white cross at the centre. It is
// drawn at the face size, not scaled from 120.
func calibrationSVG(size int) string {
	var b strings.Builder
	rect := func(x, y, w, h float64, fill string) {
		b.WriteString(`<rect x="` + jsfmt.String(x) + `" y="` + jsfmt.String(y) + `" width="` + jsfmt.String(w) +
			`" height="` + jsfmt.String(h) + `" fill="` + fill + `"/>`)
	}
	s := float64(size)
	for i, c := range calibrationBands {
		o := float64(i * 2)
		rect(o, o, s-2*o, s-2*o, c)
	}
	o := float64(len(calibrationBands) * 2)
	rect(o, o, s-2*o, s-2*o, "#303236")
	c := s / 2
	rect(c-1, o, 2, s-2*o, "#FFFFFF")
	rect(o, c-1, s-2*o, 2, "#FFFFFF")
	return svg(num(size), num(size), b.String())
}

// borderSVG is a line along the edge of the face, of the width of the
// ring: the border of a failure, or the outline of a lit key. Its
// corners are as in the TS tally, which drew the failure border 3 px
// wide.
func borderSVG(k theme.KeyLayout, width float64, color string) string {
	in := k.Border / 2
	return `<rect x="` + jsfmt.String(in) + `" y="` + jsfmt.String(in) +
		`" width="` + jsfmt.String(width-k.Border) + `" height="` + jsfmt.String(float64(theme.KeySize)-k.Border) +
		`" rx="` + jsfmt.String(math.Max(0, k.Radius-in+0.5)) + `" fill="none" stroke="` + color +
		`" stroke-width="` + jsfmt.String(k.Border) + `"/>`
}

// faceTone gives the colours of a face in its tone, with the preset's
// use of the key's accent, the live style and the on style. bar is the
// colour of the bar along the top edge, outline the colour of the line
// along the edge, corners the colour of the corners of the on style;
// "" is none.
func (r Renderer) faceTone(face view.Face) (tone theme.Tone, bar, outline, corners string) {
	tone, bar, outline, corners = r.presetTone(face)
	if face.IconColor != "" {
		tone.Icon = face.IconColor
	}
	return tone, bar, outline, corners
}

// presetTone is faceTone before the icon colour of the face.
func (r Renderer) presetTone(face view.Face) (tone theme.Tone, bar, outline, corners string) {
	l := r.layout()
	colors := l.Colors
	tone, _ = colors.Tone(face.Tone)
	use := theme.AccentNone
	if face.Accent != "" {
		use = colors.Base().Accent(face.Tone)
	}
	switch use {
	case theme.AccentFill:
		tone = theme.InkedTone(face.Tone, face.Accent)
	case theme.AccentBar:
		tone, _ = colors.Tone("idle")
		tone.Icon, tone.Sub, bar = face.Accent, face.Accent, face.Accent
		return tone, bar, "", ""
	case theme.AccentTint:
		tone.Icon = theme.Mix(tone.BG, face.Accent, theme.AccentTintMix)
	case theme.AccentIcon:
		tone.Icon = face.Accent
	}
	if face.Tone == "on" && l.LiveStyle() == theme.LiveOutline && l.OnStyle() == theme.OnCorners {
		// The full colour of a lit key, on the idle background.
		active, _ := colors.Tone("active")
		tone, _ = colors.Tone("idle")
		tone.Icon, tone.Label, tone.Sub = active.BG, active.BG, active.BG
		return tone, "", "", active.BG
	}
	if theme.Lit(face.Tone) && l.LiveStyle() == theme.LiveOutline {
		idle, _ := colors.Tone("idle")
		c := tone.BG
		tone = theme.Tone{BG: theme.Mix(idle.BG, c, theme.OutlineTint), Icon: c, Label: c, Sub: c}
		outline = c
	}
	return tone, "", outline, ""
}

// toneColour gives the main colour of a tone on a key: the accent where
// the preset makes it the main colour, else the background of the tone. ok is false for
// no tone or an unknown one.
func (r Renderer) toneColour(tone, accent string) (string, bool) {
	colors := r.layout().Colors
	t, ok := colors.Tone(tone)
	if !ok || tone == "" {
		return "", false
	}
	if accent != "" && colors.Base().Accent(tone).Main() {
		return accent, true
	}
	return t.BG, true
}

// The dot before the state word, in em of the state word: its
// radius, and the space from the dot to the word. At a state word of
// 17 px, the dot is 3.6 px in radius and the space is 4.75 px.
const (
	liveDotR   = 3.6 / 17
	liveDotGap = 4.75 / 17
)

// dot gives the colour of the dot before the state word, or "" for none:
// a key that is live, in the outline style, has a dot in the level colour,
// and a key that runs has one in the colour of its word.
func (r Renderer) dot(face view.Face, outline string) string {
	switch {
	case !r.layout().Key.LiveDot || face.Warn:
	case face.Tone == "active" && outline != "":
		return r.lcd().Level
	case face.Tone == theme.RunningTone:
		return r.layout().Colors.RunningColor()
	}
	return ""
}

// design is a face on the 120 px key, or on a key that is wider: width is
// 120 px or more. The edge follows the width, and all that is inside
// moves to the middle.
func (r Renderer) design(face view.Face, width float64) string {
	const size = 120.0
	sz, wide := num(theme.KeySize), jsfmt.String(width)
	k := r.layout().Key
	colors := r.layout().Colors
	warn := colors.WarnColor()
	hasBackground := face.HasBackground && !face.Warn
	tone := colors.Base().OnImage
	var bar, outline, corners string
	switch {
	case face.Warn:
		tone, _ = colors.Tone("idle")
	case !hasBackground:
		tone, bar, outline, corners = r.faceTone(face)
	}
	// On a picture, one weight heavier (to 700 at most), so the words hold
	// against it.
	labelWeight, subWeight := k.LabelWeight, k.SubWeight
	if hasBackground {
		labelWeight, subWeight = min(labelWeight+100, 700), min(subWeight+100, 700)
	}
	label := jsfmt.Upper(face.Label)
	sub := jsfmt.Upper(face.Sub)
	subColor := tone.Sub
	if face.Warn {
		sub, subColor = jsfmt.Upper(view.FailedWord), warn
		if face.Reason != "" {
			sub = jsfmt.Upper(face.Reason)
		}
	}
	// A refused press keeps its badge, such as the Bluetooth rune.
	badge := !face.Warn || face.Reason != ""
	maxWidth := size - 2*k.PadX

	var lines []string
	fitSize := k.Label
	switch {
	case face.Lines[0] != "":
		lines, fitSize = r.fitLines(k, face.Lines, maxWidth)
	case label != "":
		lines, fitSize = fitLabelIn(r.M, k, label, maxWidth)
	}
	subSize := math.Min(k.Sub, fitSize)
	if face.Reason != "" && face.Warn {
		// A reason gets smaller to fit on one line.
		if w := r.M.Width(sub, subSize, subWeight, k.LetterSpacing); w > maxWidth {
			subSize = math.Floor(subSize*maxWidth/w*2) / 2
		}
	}
	if face.SubFallback != "" && !face.Warn && sub != "" && r.M.Width(sub, subSize, subWeight, k.LetterSpacing) > maxWidth {
		sub = jsfmt.Upper(face.SubFallback)
	}
	// The battery percent follows the state word, as one line.
	var subRun stateLine
	if face.Badge == view.BadgeBattery && !face.Warn {
		subRun = stateLine{word: sub, battery: face.Battery}
		if sub != "" {
			subRun.word += " · "
		}
		sub = subRun.word + "%"
		subSize = r.fitState(k, subRun, subSize, subWeight, maxWidth)
	}
	labelCap := capHeight(fitSize)
	labelHeight := 0.0
	if len(lines) > 0 {
		labelHeight = labelCap + float64(len(lines)-1)*fitSize*k.LinePitch
	}
	subCap := 0.0
	if sub != "" {
		subCap = capHeight(subSize)
	}
	textHeight := labelHeight
	if sub != "" {
		if labelHeight != 0 {
			textHeight += k.LabelToSub
		}
		textHeight += subCap
	}

	// Two lines of label take room from the icon, so the whole still fits.
	// The slot is the room of the icon in the stack.
	slot := 0.0
	if face.Icon != nil {
		slot = k.Icon
	}
	room := size - 2*k.PadY
	gap := 0.0
	if face.Icon != nil && textHeight != 0 {
		gap = k.IconToLabel
	}
	if slot+gap+textHeight > room {
		slot = math.Max(math.Min(k.MinIcon, k.Icon), room-gap-textHeight)
	}
	// With no label, the icon takes the room of the label; with no
	// state word too, also the room of the state word.
	if face.Icon != nil && len(lines) == 0 && k.IconAlone > k.Icon {
		slot = k.IconAlone
		if sub == "" {
			slot += k.IconToLabel + capHeight(math.Min(k.Sub, k.Label))
		}
		slot = math.Min(slot, math.Min(room-gap-textHeight, size-2*k.PadX))
	}
	// A badge makes the icon smaller, so that the two do not touch. The
	// icon sits at the bottom of its slot, so the words stay where a face
	// with no badge has them.
	iconSize := slot
	if face.Icon != nil && face.Badge != view.BadgeNone && badge {
		iconSize = math.Min(slot, math.Max(math.Min(k.MinIcon, k.Icon), k.Icon-badgeIconCut))
	}
	total := slot + gap + textHeight
	y := (size - total) / 2

	var b strings.Builder
	b.WriteString(`<rect width="` + wide + `" height="` + sz + `" fill="` + theme.KeyOutside + `"/>`)
	b.WriteString(`<rect width="` + wide + `" height="` + sz + `" rx="` + jsfmt.String(k.Radius) + `" fill="` + tone.BG + `"/>`)
	if hasBackground {
		overlay := math.Max(0, math.Min(1, face.Background.Overlay))
		b.WriteString(`<clipPath id="face"><rect width="` + wide + `" height="` + sz + `" rx="` + jsfmt.String(k.Radius) + `"/></clipPath>` +
			`<g clip-path="url(#face)"><image href="` + esc(face.Background.Image) + `" width="` + wide + `" height="` + sz +
			`" preserveAspectRatio="xMidYMid slice"/>` +
			`<rect width="` + wide + `" height="` + sz + `" fill="#000000" fill-opacity="` + jsfmt.String(overlay) + `"/></g>`)
	}
	if bar != "" {
		b.WriteString(`<clipPath id="bar"><rect width="` + wide + `" height="` + sz + `" rx="` + jsfmt.String(k.Radius) + `"/></clipPath>` +
			`<g clip-path="url(#bar)"><rect width="` + wide + `" height="` + jsfmt.String(k.Border) + `" fill="` + bar + `"/></g>`)
	}
	switch {
	case face.Warn:
		b.WriteString(borderSVG(k, width, warn))
	case outline != "":
		b.WriteString(borderSVG(k, width, outline))
	case corners != "":
		b.WriteString(cornersSVG(k, width, corners))
	}
	if width != size {
		b.WriteString(`<g transform="translate(` + jsfmt.String((width-size)/2) + ` 0)">`)
	}
	if face.Icon != nil {
		b.WriteString(iconSVG(*face.Icon, (size-iconSize)/2, y+slot-iconSize, iconSize, k.StrokeWidth, tone.Icon))
		y += slot + gap
	}
	for i, line := range lines {
		w := r.M.Width(line, fitSize, labelWeight, k.LetterSpacing)
		b.WriteString(textSVG(textRun{
			text: line, x: (size - w) / 2, baseline: y + labelCap + float64(i)*fitSize*k.LinePitch,
			size: fitSize, weight: labelWeight, fill: tone.Label, letterSpacing: k.LetterSpacing,
		}))
	}
	y += labelHeight
	if sub != "" {
		if labelHeight != 0 {
			y += k.LabelToSub
		}
		battery := face.Badge == view.BadgeBattery && !face.Warn
		var w float64
		if battery {
			w = r.stateWidth(k, subRun, subSize, subWeight)
		} else {
			w = r.M.Width(sub, subSize, subWeight, k.LetterSpacing)
		}
		// The dot and the word are one group in the centre.
		x := (size - w) / 2
		if dot := r.dot(face, outline); dot != "" {
			dotR, dotGap := liveDotR*subSize, liveDotGap*subSize
			x = (size - (2*dotR + dotGap + w)) / 2
			b.WriteString(`<circle cx="` + jsfmt.N(x+dotR) + `" cy="` + jsfmt.N(y+subCap/2) + `" r="` + jsfmt.N(dotR) +
				`" fill="` + dot + `"/>`)
			x += 2*dotR + dotGap
		}
		if battery {
			b.WriteString(r.stateSVG(k, colors, subRun, x, y+subCap, subSize, subWeight, subColor))
		} else {
			b.WriteString(textSVG(textRun{
				text: sub, x: x, baseline: y + subCap,
				size: subSize, weight: subWeight, fill: subColor, letterSpacing: k.LetterSpacing,
			}))
		}
	}
	if badge {
		b.WriteString(badgeSVG(face, tone, colors))
	}
	if width != size {
		b.WriteString("</g>")
	}
	if !face.Warn {
		if face.Hold > 0 {
			ring := RingColor(tone, colors.WarnColor())
			if face.RingTone == theme.RunningTone {
				ring = RingColor(tone, colors.RunningColor())
			} else if c, ok := r.toneColour(face.RingTone, face.Accent); ok {
				ring = c
			}
			b.WriteString(ringSVG(face.Hold, width, size, k.Radius, k.Border, tone.Label, ring))
		}
	}
	return svg(wide, sz, b.String())
}
