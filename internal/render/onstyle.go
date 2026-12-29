package render

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/theme"
)

// edge is the line along the edge of the face that borderSVG draws: a
// rounded square from (in, in), side long, with corners of radius r.
type edge struct{ in, side, r float64 }

func edgeOf(k theme.KeyLayout) edge {
	in := k.Border / 2
	return edge{in: in, side: float64(theme.Key.Size) - k.Border, r: math.Max(0, k.Radius-in+0.5)}
}

// straight is the length of one straight part, arc of one corner.
func (e edge) straight() float64 { return e.side - 2*e.r }
func (e edge) arc() float64      { return math.Pi / 2 * e.r }

// length is the length of the whole edge.
func (e edge) length() float64 { return 4 * (e.straight() + e.arc()) }

// corner gives the distance along the edge to the middle of corner i,
// from the start of the top straight part, clockwise. Corner 0 is the
// top right.
func (e edge) corner(i int) float64 {
	return float64(i)*(e.straight()+e.arc()) + e.straight() + e.arc()/2
}

// at gives the point at the distance s along the edge, from the start of
// the top straight part, clockwise. s wraps.
func (e edge) at(s float64) (x, y float64) {
	s = math.Mod(s, e.length())
	if s < 0 {
		s += e.length()
	}
	part := e.straight() + e.arc()
	side := int(s / part)
	t := s - float64(side)*part
	// The side in a frame where it runs along the top, left to right.
	var lx, ly float64
	if t < e.straight() {
		lx, ly = e.r+t, 0
	} else {
		a := (t - e.straight()) / math.Max(e.r, 1e-9)
		lx, ly = e.side-e.r+e.r*math.Sin(a), e.r-e.r*math.Cos(a)
	}
	// Turn the frame by side × 90° about the centre.
	c := e.side / 2
	dx, dy := lx-c, ly-c
	for range side % 4 {
		dx, dy = -dy, dx
	}
	return e.in + c + dx, e.in + c + dy
}

// run gives path data that follows the edge from the distance from to
// to, with a point at least each pixel.
func (e edge) run(from, to float64) string {
	n := max(1, int(math.Ceil(to-from)))
	var b strings.Builder
	for i := 0; i <= n; i++ {
		x, y := e.at(from + (to-from)*float64(i)/float64(n))
		if i == 0 {
			b.WriteString("M")
		} else {
			b.WriteString("L")
		}
		b.WriteString(jsfmt.N(x) + " " + jsfmt.N(y))
	}
	return b.String()
}

// strokeSVG is path data stroked in a colour with butt ends.
func strokeSVG(d, color string, width float64) string {
	return `<path d="` + d + `" fill="none" stroke="` + color + `" stroke-width="` + jsfmt.String(width) +
		`" stroke-linejoin="round"/>`
}

// marks gives the number of marks along the edge for a period: a
// multiple of 4, so that each corner has a mark at its middle.
func (e edge) marks(period float64) int {
	return max(4, 4*int(math.Round(e.length()/period/4)))
}

// onPatternSVG draws the pattern of an on style in a colour: dashes,
// dots, corner brackets or a hatched band. OnTone and an unknown style
// draw nothing.
func onPatternSVG(k theme.KeyLayout, style, color string) string {
	e := edgeOf(k)
	w := k.Border
	switch style {
	case theme.OnDashed:
		// Dashes 3 border widths long, with gaps of 2.
		n := e.marks(5 * w)
		step := e.length() / float64(n)
		dash := step * 3 / 5
		var b strings.Builder
		for i := range n {
			mid := e.corner(0) + float64(i)*step
			b.WriteString(e.run(mid-dash/2, mid+dash/2))
		}
		return strokeSVG(b.String(), color, w)
	case theme.OnDotted:
		// Dots one border width wide, with gaps of one.
		n := e.marks(2 * w)
		step := e.length() / float64(n)
		var b strings.Builder
		for i := range n {
			x, y := e.at(e.corner(0) + float64(i)*step)
			b.WriteString(`<circle cx="` + jsfmt.N(x) + `" cy="` + jsfmt.N(y) + `" r="` + jsfmt.String(w/2) + `" fill="` + color + `"/>`)
		}
		return b.String()
	case theme.OnCorners:
		// Each arm runs a fifth of the side past the corner.
		arm := e.arc()/2 + e.side/5
		var b strings.Builder
		for i := range 4 {
			b.WriteString(e.run(e.corner(i)-arm, e.corner(i)+arm))
		}
		return strokeSVG(b.String(), color, w)
	case theme.OnHatch:
		// A band of 2 border widths along the top edge, with stripes
		// at 45° one border width wide, in the shape of the face.
		size := float64(theme.Key.Size)
		h := 2 * w
		var b strings.Builder
		for x := -h; x < size+h; x += 2 * w {
			b.WriteString(`<path d="M` + jsfmt.N(x) + ` 0L` + jsfmt.N(x+w) + ` 0L` + jsfmt.N(x+w-h) + ` ` + jsfmt.N(h) +
				`L` + jsfmt.N(x-h) + ` ` + jsfmt.N(h) + `Z" fill="` + color + `"/>`)
		}
		sz := jsfmt.String(size)
		return `<clipPath id="hatch"><rect width="` + sz + `" height="` + sz + `" rx="` + jsfmt.String(k.Radius) + `"/></clipPath>` +
			`<g clip-path="url(#hatch)">` + b.String() + `</g>`
	}
	return ""
}
