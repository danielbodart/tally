package render

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The panels of the configuration mode. Their sizes are fixed: they do
// not follow the layout, so a layout that is being tuned cannot make
// them hard to read. Only the colours come from the theme.

// editor holds the fixed sizes of the configuration mode's panels.
var editor = struct {
	padX, captionBase, captionSize float64
	prevBase, curBase, nextBase    float64
	rowSize, curSize               float64
	barX, barY, barW, barH         float64
	valueBase, valueSize           float64
	bottomBase, bottomSize         float64
}{
	padX: 14, captionBase: 20, captionSize: 13,
	prevBase: 46, curBase: 72, nextBase: 93, rowSize: 15, curSize: 24,
	barX: 6, barY: 52, barW: 3, barH: 24,
	valueBase: 62, valueSize: 36,
	bottomBase: 96, bottomSize: 11,
}

const captionSpacing = 0.08

func (r Renderer) editorCaption(text string, x, baseline float64, fill string, right bool) string {
	t := jsfmt.Upper(text)
	if right {
		x -= r.M.Width(t, editor.captionSize, 600, captionSpacing)
	}
	return textSVG(textRun{text: t, x: x, baseline: baseline, size: editor.captionSize, weight: 600, fill: fill, letterSpacing: captionSpacing})
}

// plainText draws text with no letter spacing; right aligns its end at x.
func (r Renderer) plainText(text string, x, baseline, size float64, weight int, fill string, right bool) string {
	if right {
		x -= r.M.Width(text, size, weight, 0)
	}
	return textSVG(textRun{text: text, x: x, baseline: baseline, size: size, weight: weight, fill: fill})
}

// nixTag draws the amber NIX tag with its right end at right. It gives
// the SVG and the x of its left end.
func (r Renderer) nixTag(right float64) (string, float64) {
	const size, padX, h = 11.0, 4.0, 14.0
	w := r.M.Width("NIX", size, 700, captionSpacing) + 2*padX
	x := right - w
	y := editor.captionBase - capHeight(editor.captionSize)/2 - h/2
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.N(h) + `" rx="2" fill="` + theme.LCD().Right + `"/>` +
		textSVG(textRun{text: "NIX", x: x + padX, baseline: y + h/2 + capHeight(size)/2, size: size, weight: 700, fill: theme.LCD().BG, letterSpacing: captionSpacing}), x
}

func dot(cx, cy float64) string {
	return `<circle cx="` + jsfmt.N(cx) + `" cy="` + jsfmt.N(cy) + `" r="4" fill="` + theme.LCD().Right + `"/>`
}

func (r Renderer) wheel(w view.Wheel) string {
	lcd := theme.LCD()
	right := panelW - editor.padX
	var b strings.Builder
	b.WriteString(r.editorCaption(w.Caption, editor.padX, editor.captionBase, lcd.Muted, false))
	count := jsfmt.String(float64(w.Index+1)) + "/" + jsfmt.String(float64(w.Count))
	b.WriteString(r.plainText(count, right, editor.captionBase, editor.captionSize, 600, lcd.Muted, true))
	if w.Nix {
		tag, _ := r.nixTag(right - r.M.Width(count, editor.captionSize, 600, 0) - 8)
		b.WriteString(tag)
	}
	row := func(text string, baseline float64, hasDot bool, chip string) {
		if text == "" {
			return
		}
		x := editor.padX
		if chip != "" {
			b.WriteString(chipSVG(x, baseline-10, 10, chip))
			x += 16
		}
		maxW := right - x
		if hasDot {
			maxW -= 12
		}
		b.WriteString(r.plainText(ellipsize(r.M, text, editor.rowSize, 500, maxW, 0), x, baseline, editor.rowSize, 500, theme.Now().Dim, false))
		if hasDot {
			b.WriteString(dot(panelW-10, baseline-5))
		}
	}
	row(w.Prev, editor.prevBase, w.PrevDot, w.PrevChip)
	b.WriteString(`<rect x="` + jsfmt.String(editor.barX) + `" y="` + jsfmt.String(editor.barY) + `" width="` + jsfmt.String(editor.barW) +
		`" height="` + jsfmt.String(editor.barH) + `" rx="` + jsfmt.String(editor.barW/2) + `" fill="` + lcd.Right + `"/>`)
	x := editor.padX
	if w.CurChip != "" {
		b.WriteString(chipSVG(x, editor.curBase-capHeight(editor.curSize), 16, w.CurChip))
		x += 22
	}
	maxW := right - x
	if w.CurDot {
		maxW -= 14
	}
	b.WriteString(r.plainText(ellipsize(r.M, w.Cur, editor.curSize, 700, maxW, 0), x, editor.curBase, editor.curSize, 700, lcd.Text, false))
	if w.CurDot {
		b.WriteString(dot(panelW-12, editor.curBase-8))
	}
	if w.Refusal != "" {
		b.WriteString(r.plainText(ellipsize(r.M, w.Refusal, 13, 600, right-editor.padX, 0), editor.padX, editor.nextBase, 13, 600, theme.Amber, false))
	} else {
		row(w.Next, editor.nextBase, w.NextDot, w.NextChip)
	}
	return b.String()
}

// chipSVG is a square of a colour, with a faint ring when the colour is
// close to the strip's black.
func chipSVG(x, y, size float64, color string) string {
	ring := ""
	if theme.Contrast(color, theme.LCD().BG) < 1.6 {
		ring = ` stroke="` + theme.Now().Dim + `" stroke-width="1"`
	}
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(size) + `" height="` + jsfmt.N(size) +
		`" rx="2" fill="` + color + `"` + ring + `/>`
}

func (r Renderer) value(v view.Value) string {
	lcd := theme.LCD()
	right := panelW - editor.padX
	var b strings.Builder
	captionRight := right
	if v.Nix {
		tag, x := r.nixTag(right)
		b.WriteString(tag)
		captionRight = x - 6
	}
	caption := ellipsize(r.M, jsfmt.Upper(v.Caption), editor.captionSize, 600, captionRight-editor.padX, captionSpacing)
	b.WriteString(textSVG(textRun{text: caption, x: editor.padX, baseline: editor.captionBase, size: editor.captionSize, weight: 600, fill: lcd.Muted, letterSpacing: captionSpacing}))
	fill := lcd.Text
	if v.Amber {
		fill = lcd.Right
	}
	valueRight := right
	if v.Was != "" {
		b.WriteString(r.plainText(v.Was, right, editor.valueBase, 13, 500, lcd.Muted, true))
		valueRight = right - r.M.Width(v.Was, 13, 500, 0) - 8
	}
	b.WriteString(r.plainText(ellipsize(r.M, v.Value, editor.valueSize, 700, valueRight-editor.padX, 0), editor.padX, editor.valueBase, editor.valueSize, 700, fill, false))
	if v.HasBar {
		const y, h = 78.0, 6.0
		width := right - editor.padX
		bar := func(w float64, color string) {
			b.WriteString(`<rect x="` + jsfmt.String(editor.padX) + `" y="` + jsfmt.String(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.String(h) +
				`" rx="` + jsfmt.String(h/2) + `" fill="` + color + `"/>`)
		}
		bar(width, lcd.Track)
		if f := math.Max(0, math.Min(1, v.Fraction)); f > 0 {
			bar(math.Max(h, width*f), lcd.Right)
		}
		x := editor.padX + width*math.Max(0, math.Min(1, v.Base))
		b.WriteString(`<rect x="` + jsfmt.N(x-1) + `" y="` + jsfmt.String(y-4) + `" width="2" height="` + jsfmt.String(h+8) + `" fill="` + lcd.Text + `"/>`)
	}
	if v.Refusal != "" {
		b.WriteString(r.plainText(ellipsize(r.M, v.Refusal, 13, 600, right-editor.padX, 0), editor.padX, editor.bottomBase, 13, 600, theme.Amber, false))
	} else {
		if v.Hint != "" {
			b.WriteString(r.plainText(v.Hint, editor.padX, editor.bottomBase, editor.bottomSize, 500, theme.Now().Dim, false))
		}
		if v.Range != "" {
			b.WriteString(r.plainText(v.Range, right, editor.bottomBase, editor.bottomSize, 500, theme.Now().Dim, true))
		}
	}
	return b.String()
}

// testPattern is the panel's test pattern: 2 px bands from each edge, as
// on the keys, a dark inside, the content box of the level and balance
// panels in white and that of the now-playing panel in blue.
func (r Renderer) testPattern() string {
	l := r.layout().Panel
	var b strings.Builder
	rect := func(x, y, w, h float64, fill string) {
		b.WriteString(`<rect x="` + jsfmt.String(x) + `" y="` + jsfmt.String(y) + `" width="` + jsfmt.String(w) +
			`" height="` + jsfmt.String(h) + `" fill="` + fill + `"/>`)
	}
	for i, c := range calibrationBands {
		o := float64(i * 2)
		rect(o, o, panelW-2*o, panelH-2*o, c)
	}
	o := float64(len(calibrationBands) * 2)
	rect(o, o, panelW-2*o, panelH-2*o, "#303236")
	outline := func(top, right, bottom, left float64, color string) {
		b.WriteString(`<rect x="` + jsfmt.N(left+0.5) + `" y="` + jsfmt.N(top+0.5) + `" width="` + jsfmt.N(math.Max(0, panelW-left-right-1)) +
			`" height="` + jsfmt.N(math.Max(0, panelH-top-bottom-1)) + `" fill="none" stroke="` + color + `" stroke-width="1"/>`)
	}
	n := l.Now
	outline(n.PadTop, n.PadRight, n.PadBottom, n.PadLeft, theme.LCD().Left)
	outline(l.PadTop, l.PadRight, l.PadBottom, l.PadLeft, "#FFFFFF")
	return svg(jsfmt.String(panelW), jsfmt.String(panelH), b.String())
}
