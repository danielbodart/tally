package render

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
)

// The ring of a hold: a line along the edge of the face that grows
// clockwise from the top centre while a key is held for its long press.
// Under it, the whole ring shows faintly, so the end is clear.

// The ring has the width of the theme's key border (Key.Border), with
// its centre line half of that from the edge of the face. ringTrack is
// the opacity of the faint ring.
const (
	ringTrack = 0.18
	// ringContrast is the least contrast of the warn colour on the
	// face for the ring to use it.
	ringContrast = 3.0
)

// RingColor gives the colour of the ring on a tone: the warn colour
// (amber) where it reads, as on the dark faces; else the label colour of
// the tone, as white on red and dark on amber or green.
func RingColor(tone theme.Tone, c theme.Colors) string {
	if w := c.WarnColor(); theme.Contrast(w, tone.BG) >= ringContrast {
		return w
	}
	return tone.Label
}

// ringSVG draws the faint ring and the ring to progress p (0 to 1) of
// the way round, in colour ring, on a face with corners of radius.
func ringSVG(p, faceWidth, radius, width float64, tone theme.Tone, ring string) string {
	inset := width / 2
	r := math.Max(0, radius-inset)
	full := ringPath(1, faceWidth, r, inset)
	var b strings.Builder
	b.WriteString(`<path d="` + full + `" fill="none" stroke="` + tone.Label + `" stroke-opacity="` + jsfmt.String(ringTrack) +
		`" stroke-width="` + jsfmt.String(width) + `"/>`)
	d := full
	if p < 1 {
		d = ringPath(p, faceWidth, r, inset)
	}
	b.WriteString(`<path d="` + d + `" fill="none" stroke="` + ring + `" stroke-width="` + jsfmt.String(width) +
		`" stroke-linecap="round" stroke-linejoin="round"/>`)
	return b.String()
}

// ringPath gives the path of the ring from the top centre, clockwise, to
// p of the way round: a rounded rectangle inset in from the face, which is
// width x 120 px, with corners of radius r. At p >= 1 it is closed.
func ringPath(p, width, r, inset float64) string {
	mid := width / 2
	lo, hi, right := inset, 120-inset, width-inset
	side, top := hi-lo-2*r, right-lo-2*r
	arc := math.Pi * r / 2
	// The parts in order: a line, or a quarter arc round a centre from
	// an angle (0 is east, and the angle grows clockwise, as y grows
	// down).
	type part struct {
		arc            bool
		x0, y0, x1, y1 float64 // a line
		cx, cy, a0     float64 // an arc
		length         float64
	}
	parts := []part{
		{x0: mid, y0: lo, x1: right - r, y1: lo, length: top / 2},
		{arc: true, cx: right - r, cy: lo + r, a0: -math.Pi / 2, length: arc},
		{x0: right, y0: lo + r, x1: right, y1: hi - r, length: side},
		{arc: true, cx: right - r, cy: hi - r, a0: 0, length: arc},
		{x0: right - r, y0: hi, x1: lo + r, y1: hi, length: top},
		{arc: true, cx: lo + r, cy: hi - r, a0: math.Pi / 2, length: arc},
		{x0: lo, y0: hi - r, x1: lo, y1: lo + r, length: side},
		{arc: true, cx: lo + r, cy: lo + r, a0: math.Pi, length: arc},
		{x0: lo + r, y0: lo, x1: mid, y1: lo, length: top / 2},
	}
	total := 2*side + 2*top + 4*arc
	left := math.Max(0, math.Min(1, p)) * total
	var b strings.Builder
	b.WriteString("M" + jsfmt.N(mid) + " " + jsfmt.N(lo))
	for _, pt := range parts {
		if left <= 0 {
			break
		}
		f := math.Min(1, left/pt.length)
		if pt.length == 0 {
			f = 1
		}
		left -= pt.length
		if !pt.arc {
			b.WriteString("L" + jsfmt.N(pt.x0+(pt.x1-pt.x0)*f) + " " + jsfmt.N(pt.y0+(pt.y1-pt.y0)*f))
			continue
		}
		if r == 0 {
			continue
		}
		a := pt.a0 + f*math.Pi/2
		b.WriteString("A" + jsfmt.N(r) + " " + jsfmt.N(r) + " 0 0 1 " + jsfmt.N(pt.cx+r*math.Cos(a)) + " " + jsfmt.N(pt.cy+r*math.Sin(a)))
	}
	if p >= 1 {
		b.WriteString("Z")
	}
	return b.String()
}
