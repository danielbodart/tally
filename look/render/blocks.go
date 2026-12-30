package render

import (
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The views over the whole strip, from the mockup of the AV deck: the
// controls (blocks on a grid of 8 units of 100 px) and the big view of
// a dial (a level, or a row of 8 tiles over a list). Each panel draws
// its part of the 800 x 100 view, as the strip view does. The sizes are
// fixed: the strip is read from a distance in a dark room.

// The colours of the blocks, from the mockup.
const (
	blockFill    = "#26282C"
	blockPressed = "#3A3D42"
	blockDark    = "#0E0F11"
	blockPart    = "#17181B"
	blockBorder  = "#26282C"
	blockIcon    = "#E9EAEC"
	blockOff     = "#7A7D84"
	blockSoft    = "#C9CBD0"
	tileFill     = "#141518"
	stripGrey    = "#5C5F66"
)

// blockPad is the space round a block: 5 px at the sides, 6 px on top
// and below.
const blockPadX, blockPadY = 5.0, 6.0

func (r Renderer) part(part int, body string) string {
	return svg(jsfmt.String(panelW), jsfmt.String(panelH),
		`<g transform="translate(`+jsfmt.String(-float64(part)*panelW)+` 0)">`+body+`</g>`)
}

// ControlsStrip gives a controls view as one 800 x 100 image, for a
// review.
func (r Renderer) ControlsStrip(c view.Controls) string {
	return svg(jsfmt.String(float64(theme.LCD().Width)), jsfmt.String(panelH), r.controlsBody(c, all))
}

// BigStrip gives a big view as one 800 x 100 image, for a review.
func (r Renderer) BigStrip(b view.Big) string {
	return svg(jsfmt.String(float64(theme.LCD().Width)), jsfmt.String(panelH), r.bigBody(b, all))
}

// ControlsPart gives the part of a controls view that a panel shows. It
// holds only the blocks over the panel, so a frame of a change costs
// less on a small computer.
func (r Renderer) ControlsPart(c view.Controls) string {
	return r.part(c.Part, r.controlsBody(c, units{c.Part * 2, c.Part*2 + 2}))
}

// BigPart gives the part of a big view that a panel shows.
func (r Renderer) BigPart(b view.Big) string {
	return r.part(b.Part, r.bigBody(b, units{b.Part * 2, b.Part*2 + 2}))
}

// units is a range of grid units: from, to (not included).
type units struct{ from, to int }

var all = units{0, view.Units}

// has tells if the units start, start+span overlap the range.
func (u units) has(start, span int) bool { return start < u.to && start+span > u.from }

func (r Renderer) background() string {
	return `<rect width="` + jsfmt.String(float64(theme.LCD().Width)) + `" height="` + jsfmt.String(panelH) + `" fill="` + r.lcd().BG + `"/>`
}

func (r Renderer) controlsBody(c view.Controls, u units) string {
	var b strings.Builder
	b.WriteString(r.background())
	if c.Shift <= 0 || c.Dir == 0 {
		b.WriteString(r.row(c.Row, u))
		return b.String()
	}
	dir := float64(c.Dir)
	shift := jsfmt.RoundTo(min(c.Shift, 1), 1000)
	b.WriteString(`<g transform="translate(0 ` + jsfmt.N(-shift*panelH*dir) + `)">` + r.row(c.Row, u) + `</g>`)
	b.WriteString(`<g transform="translate(0 ` + jsfmt.N((1-shift)*panelH*dir) + `)">` + r.row(c.Next, u) + `</g>`)
	return b.String()
}

func (r Renderer) row(row view.Row, u units) string {
	var b strings.Builder
	for _, bk := range row.Blocks[:row.Count] {
		if u.has(bk.Start, bk.Span) {
			b.WriteString(r.block(bk))
		}
	}
	return b.String()
}

// caps draws a caption in capitals, 12 px, with letter spacing; right
// aligns its end at x.
func (r Renderer) caps(text string, x, baseline, size float64, fill string, right bool) string {
	t := jsfmt.Upper(text)
	if right {
		x -= r.M.Width(t, size, 600, captionSpacing)
	}
	return textSVG(textRun{text: t, x: x, baseline: baseline, size: size, weight: 600, fill: fill, letterSpacing: captionSpacing})
}

// centred draws text with its centre at cx.
func (r Renderer) centre(text string, cx, baseline, size float64, weight int, fill string, spacing float64) string {
	w := r.M.Width(text, size, weight, spacing)
	return textSVG(textRun{text: text, x: cx - w/2, baseline: baseline, size: size, weight: weight, fill: fill, letterSpacing: spacing})
}

func rect(x, y, w, h, rx float64, fill string) string {
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.N(h) +
		`" rx="` + jsfmt.N(rx) + `" fill="` + fill + `"/>`
}

func outline(x, y, w, h, rx, width float64, color string) string {
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.N(h) +
		`" rx="` + jsfmt.N(rx) + `" fill="none" stroke="` + color + `" stroke-width="` + jsfmt.N(width) + `"/>`
}

func (r Renderer) block(bk view.Block) string {
	lcd := r.lcd()
	x := float64(bk.Start*view.UnitWidth) + blockPadX
	y := blockPadY
	w := float64(bk.Span*view.UnitWidth) - 2*blockPadX
	h := panelH - 2*blockPadY
	cx := x + w/2
	var b strings.Builder
	switch bk.Kind {
	case view.BlockControls:
		b.WriteString(rect(x+0.5, y+0.5, w-1, h-1, 10, blockDark))
		b.WriteString(outline(x+0.5, y+0.5, w-1, h-1, 10, 1, blockBorder))
		posW := r.M.Width(jsfmt.Upper(bk.Pos), 12, 600, captionSpacing)
		b.WriteString(r.caps(ellipsize(r.M, jsfmt.Upper(bk.Caption), 12, 600, w-24-posW-8, captionSpacing), x+12, y+22, 12, lcd.Muted, false))
		b.WriteString(r.caps(bk.Pos, x+w-12, y+22, 12, lcd.Text, true))
		// The rows of a list panel: the controls one turn back, the
		// controls now large, and the controls one turn on.
		if bk.Above != "" {
			b.WriteString(r.plainText(ellipsize(r.M, bk.Above, 14, 500, w-24, 0), x+12, y+39, 14, 500, lcd.Muted, false))
		}
		b.WriteString(r.plainText(ellipsize(r.M, jsfmt.Upper(bk.Label), 24, 700, w-24, 0), x+12, y+64, 24, 700, lcd.Text, false))
		if bk.Below != "" {
			b.WriteString(r.plainText(ellipsize(r.M, bk.Below, 14, 500, w-24, 0), x+12, y+h-8, 14, 500, lcd.Muted, false))
		}
	case view.BlockButton:
		fill := blockFill
		if bk.Pressed >= 0 {
			fill = blockPressed
		}
		b.WriteString(rect(x, y, w, h, 10, fill))
		label := jsfmt.Upper(bk.Label)
		switch {
		case bk.Icon == nil:
			size := 19.0
			if bk.Span > 1 {
				size = 22
			}
			b.WriteString(r.centre(ellipsize(r.M, label, size, 700, w-8, 0.03), cx, y+h/2+capHeight(size)/2, size, 700, lcd.Text, 0.03))
		case bk.Span > 1 && label != "":
			lw := r.M.Width(label, 22, 700, 0.03)
			total := 32 + 12 + lw
			left := cx - total/2
			b.WriteString(iconSVG(*bk.Icon, left, y+h/2-16, 32, 2, blockIcon))
			b.WriteString(textSVG(textRun{text: label, x: left + 44, baseline: y + h/2 + capHeight(22)/2, size: 22, weight: 700, fill: lcd.Text, letterSpacing: 0.03}))
		case label == "":
			b.WriteString(iconSVG(*bk.Icon, cx-20, y+h/2-20, 40, 2, blockIcon))
		default:
			// The icon and the label in a column: 32 + 7 + the caps of
			// 14 px, in the centre.
			top := y + (h-(32+7+capHeight(14)))/2
			b.WriteString(iconSVG(*bk.Icon, cx-16, top, 32, 2, blockIcon))
			b.WriteString(r.centre(ellipsize(r.M, label, 14, 600, w-8, 0.03), cx, top+32+7+capHeight(14), 14, 600, lcd.Text, 0.03))
		}
	case view.BlockCycle:
		fill := blockFill
		if bk.Pressed >= 0 {
			fill = blockPressed
		}
		b.WriteString(rect(x, y, w, h, 10, fill))
		b.WriteString(r.caps(bk.Label, x+12, y+21, 12, lcd.Muted, false))
		b.WriteString(r.caps("tap: next", x+w-12, y+21, 12, lcd.Muted, true))
		b.WriteString(r.plainText(ellipsize(r.M, jsfmt.Upper(bk.Value), 30, 700, w-24, 0), x+12, y+55, 30, 700, lcd.Level, false))
		ox := x + 12
		for i, p := range bk.Parts[:bk.Count] {
			t := jsfmt.Upper(p)
			tw := r.M.Width(t, 13, 500, 0)
			if ox+tw > x+w-12 {
				break
			}
			fill := blockOff
			if i == bk.On {
				fill = lcd.Text
			}
			b.WriteString(r.plainText(t, ox, y+h-11, 13, 500, fill, false))
			ox += tw + 10
		}
	case view.BlockChoice:
		n := max(bk.Count, 1)
		const gap = 4.0
		pw := (w - gap*float64(n-1)) / float64(n)
		size := 20.0
		if bk.Span >= 6 {
			size = 26
		}
		for i, p := range bk.Parts[:bk.Count] {
			px := x + float64(i)*(pw+gap)
			on := i == bk.On
			fill := blockPart
			switch {
			case bk.Pressed == i:
				fill = blockPressed
			case on:
				fill = blockFill
			}
			b.WriteString(rect(px, y, pw, h, 8, fill))
			if on {
				b.WriteString(rect(px+8, y+h-4, pw-16, 4, 2, lcd.Level))
			}
			color := blockSoft
			if on {
				color = lcd.Level
			}
			t := ellipsize(r.M, jsfmt.Upper(p), size, 700, pw-8, 0)
			pcx := px + pw/2
			if sw := bk.Colors[i]; sw != "" {
				top := y + (h-(10+8+capHeight(size)))/2
				b.WriteString(rect(pcx-20, top, 40, 10, 5, sw))
				b.WriteString(r.centre(t, pcx, top+18+capHeight(size), size, 700, color, 0))
			} else {
				b.WriteString(r.centre(t, pcx, y+h/2+capHeight(size)/2, size, 700, color, 0))
			}
		}
	case view.BlockDial:
		// The zone of a dial of a navigation: its two directions, what a turn
		// does, and what a push does.
		b.WriteString(rect(x+0.5, y+0.5, w-1, h-1, 10, blockDark))
		b.WriteString(outline(x+0.5, y+0.5, w-1, h-1, 10, 1, blockBorder))
		if bk.Icon != nil && bk.Icon2 != nil {
			b.WriteString(iconSVG(*bk.Icon, x+14, y+16, 30, 2, blockIcon))
			b.WriteString(iconSVG(*bk.Icon2, x+48, y+16, 30, 2, blockIcon))
		}
		b.WriteString(r.caps(ellipsize(r.M, jsfmt.Upper(bk.Label), 12, 600, w-100, captionSpacing), x+90, y+36, 12, lcd.Muted, false))
		b.WriteString(r.plainText(ellipsize(r.M, jsfmt.Upper(bk.Caption), 22, 700, w-28, 0), x+14, y+h-14, 22, 700, lcd.Text, false))
	case view.BlockText:
		b.WriteString(r.caps(bk.Caption, x+19, y+30, 12, lcd.Muted, false))
		b.WriteString(r.plainText(ellipsize(r.M, bk.Label, 32, 700, w-24, 0), x+19, y+66, 32, 700, lcd.Text, false))
	case view.BlockStatus:
		// Two columns of lines, each with a dot.
		rows := (bk.Count + 1) / 2
		colW := (w - 24) / 2
		top := y + (h-float64(rows)*22)/2
		for i, p := range bk.Parts[:bk.Count] {
			lx := x + 12 + float64(i%2)*colW
			base := top + float64(i/2)*22 + 16
			dot := bk.Colors[i]
			if dot == "" {
				dot = stripGrey
			}
			b.WriteString(`<circle cx="` + jsfmt.N(lx+4) + `" cy="` + jsfmt.N(base-6) + `" r="4" fill="` + dot + `"/>`)
			b.WriteString(r.plainText(ellipsize(r.M, jsfmt.Upper(p), 16, 500, colW-20, 0), lx+14, base, 16, 500, lcd.Muted, false))
		}
	}
	if bk.Warn {
		b.WriteString(outline(x+1, y+1, w-2, h-2, 10, 2, r.layout().Colors.WarnColor()))
	}
	return b.String()
}

func (r Renderer) bigBody(v view.Big, u units) string {
	lcd := r.lcd()
	var b strings.Builder
	b.WriteString(r.background())
	width := float64(theme.LCD().Width)
	switch v.Kind {
	case view.BigLevel:
		const pad = 26.0
		b.WriteString(r.caps(v.Caption, pad, 28, 12, lcd.Muted, false))
		numFill := lcd.Text
		if v.Muted {
			numFill = blockOff
		}
		b.WriteString(r.plainText(v.Value, pad, 80, 58, 700, numFill, false))
		if v.Unit != "" {
			nw := r.M.Width(v.Value, 58, 700, 0)
			b.WriteString(r.plainText(v.Unit, pad+nw, 80, 28, 700, numFill, false))
		}
		left := pad + 140 + pad
		if v.Icon != nil {
			b.WriteString(iconSVG(*v.Icon, left, 30, 40, 2, blockIcon))
			left += 40 + pad
		}
		right := width - pad
		bw := right - left
		b.WriteString(rect(left, 28, bw, 24, 12, lcd.Track))
		if f := max(0, min(1, v.Fraction)); f > 0 {
			fill := lcd.Level
			if v.Muted {
				fill = stripGrey
			}
			b.WriteString(rect(left, 28, jsfmt.RoundTo(bw*f, 100), 24, 12, fill))
		}
		b.WriteString(r.caps(v.Detail, left, 74, 12, lcd.Muted, false))
		hint, hintFill := v.Hint, lcd.Muted
		if v.Muted {
			hint, hintFill = "muted", r.layout().Colors.WarnColor()
		}
		b.WriteString(r.caps(hint, right, 74, 12, hintFill, true))
	case view.BigList:
		for i, t := range v.Tiles[:v.Count] {
			if u.has(i*view.TileUnits, view.TileUnits) || t.Seam && u.has(i*view.TileUnits-1, 1) {
				b.WriteString(r.tile(float64(i*view.TileUnits*view.UnitWidth), t))
			}
		}
	}
	if v.Left > 0 {
		b.WriteString(rect(0, panelH-3, jsfmt.RoundTo(width*min(v.Left, 1), 10), 3, 0, stripGrey))
	}
	return b.String()
}

// tile draws one tile of a big list at the unit that starts at x.
func (r Renderer) tile(x float64, t view.Tile) string {
	lcd := r.lcd()
	tx, ty := x+blockPadX, blockPadY
	w, h := float64(view.TileUnits*view.UnitWidth)-2*blockPadX, panelH-2*blockPadY
	var b strings.Builder
	fill := tileFill
	if t.Selected {
		fill = blockFill
	}
	b.WriteString(rect(tx, ty, w, h, 10, fill))
	if t.Now {
		b.WriteString(rect(tx+4, ty, w-8, 3, 1.5, lcd.Text))
	}
	if t.Selected {
		b.WriteString(outline(tx+1, ty+1, w-2, h-2, 9, 2, blockIcon))
	}
	b.WriteString(r.caps(ellipsize(r.M, jsfmt.Upper(t.Caption), 12, 600, w-20, captionSpacing), tx+10, ty+20, 12, lcd.Muted, false))
	name := lcd.Muted
	if t.Selected {
		name = lcd.Text
	}
	b.WriteString(r.plainText(ellipsize(r.M, t.Name, 26, 700, w-20, 0), tx+10, ty+54, 26, 700, name, false))
	switch {
	case t.Live:
		b.WriteString(`<circle cx="` + jsfmt.N(tx+14) + `" cy="` + jsfmt.N(ty+h-13) + `" r="4" fill="` + lcd.Level + `"/>`)
		b.WriteString(r.caps("live", tx+23, ty+h-9, 12, lcd.Level, false))
	case t.Now:
		b.WriteString(r.caps("now", tx+10, ty+h-9, 12, lcd.Text, false))
	}
	if t.Seam {
		b.WriteString(rect(x-1, 16, 2, panelH-32, 1, stripGrey))
	}
	return b.String()
}
