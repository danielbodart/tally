package render

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
)

// edge is the line along the edge of the face that borderSVG draws: a
// rounded square from (in, in), side long, with corners of radius r. On a
// wide face, the right half is wide px further to the right.
type edge struct{ in, side, r, wide float64 }

func edgeOf(k theme.KeyLayout, width float64) edge {
	in := k.Border / 2
	return edge{in: in, side: float64(theme.KeySize) - k.Border, r: math.Max(0, k.Radius-in+0.5), wide: width - float64(theme.KeySize)}
}

// straight is the length of one straight part, arc of one corner.
func (e edge) straight() float64 { return e.side - 2*e.r }
func (e edge) arc() float64      { return math.Pi / 2 * e.r }

// corner gives the distance along the edge to the middle of corner i,
// from the start of the top straight part, clockwise. Corner 0 is the
// top right.
func (e edge) corner(i int) float64 {
	return float64(i)*(e.straight()+e.arc()) + e.straight() + e.arc()/2
}

// at gives the point at the distance s along the edge, from the start of
// the top straight part, clockwise. s wraps.
func (e edge) at(s float64) (x, y float64) {
	part := e.straight() + e.arc()
	s = math.Mod(s, 4*part)
	if s < 0 {
		s += 4 * part
	}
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
	x, y = e.in+c+dx, e.in+c+dy
	if dx > 0 {
		x += e.wide
	}
	return x, y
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

// cornersSVG draws the corners of the on style: an L-shaped bracket at
// each corner, on the line of borderSVG. Each arm runs a fifth of the
// side past the corner.
func cornersSVG(k theme.KeyLayout, width float64, color string) string {
	e := edgeOf(k, width)
	arm := e.arc()/2 + e.side/5
	var b strings.Builder
	for i := range 4 {
		b.WriteString(e.run(e.corner(i)-arm, e.corner(i)+arm))
	}
	return `<path d="` + b.String() + `" fill="none" stroke="` + color + `" stroke-width="` + jsfmt.String(k.Border) +
		`" stroke-linejoin="round"/>`
}
