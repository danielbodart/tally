package raster

import (
	"errors"
	"math"
)

// VectorUnit is the number of steps in one pixel of a Shape.
const VectorUnit = 8

// Shape is the outline of one filled area, in steps from its own origin. The
// same letter or icon gives the same bytes at each place, so a screen that
// keeps its shapes needs each one only once.
//
// It is a list of runs: a byte with the verb (bits 6 and 7: move, line,
// quadratic, cubic), a wide mark (bit 5) and the count less one (bits 0 to
// 4), then the points. A point is the way from the last one, in two int8,
// or in two little endian int16 for a wide run. A contour closes itself.
type Shape string

// Placed is a shape on a face: the place of its origin in steps, and a flat
// colour.
type Placed struct {
	Shape   Shape
	X, Y    int
	R, G, B uint8
	Alpha   uint8
}

// RGB565 gives the nearest colour of a screen with 16 bits for each pixel. A
// cut makes the dark greys green.
func (p Placed) RGB565() uint16 {
	c := func(v uint8, top uint32) uint16 { return uint16((uint32(v)*top + 127) / 255) }
	return c(p.R, 31)<<11 | c(p.G, 63)<<5 | c(p.B, 31)
}

var errVector = errors.New("raster: the drawing has a gradient, a clip or an image")

// Vectors gives the drawing of an SVG as filled shapes, from back to front.
// A line becomes the outline of the line.
func (r *Rasterizer) Vectors(svg string, scale float64) ([]Placed, error) {
	t, err := r.parseTree(svg)
	if err != nil {
		return nil, err
	}
	var out []Placed
	z := float32(scale)
	err = vectors(t.children, transform{sx: z, sy: z}.preConcat(t.viewTs), &out)
	return out, err
}

func vectors(ns []node, ts transform, out *[]Placed) error {
	for _, n := range ns {
		var p *path
		var pt paint
		switch n := n.(type) {
		case *group:
			if n.clip != nil {
				return errVector
			}
			if err := vectors(n.children, ts.preConcat(n.ts), out); err != nil {
				return err
			}
			continue
		case *fillNode:
			p, pt = n.p, n.paint
		case *strokeNode:
			p, pt = strokeOutline(n.p, n.style), n.paint
		default:
			return errVector
		}
		if pt.gradient != nil {
			return errVector
		}
		if p == nil || pt.opacity == 0 {
			continue
		}
		for _, part := range parts(p.transform(ts)) {
			s, x, y := shapeOf(part)
			*out = append(*out, Placed{s, x, y, pt.c.r, pt.c.g, pt.c.b, pt.opacity})
		}
	}
	return nil
}

// contour is one closed line of a path.
type contour struct {
	path
	box rect
}

// parts splits a path into contours whose boxes do not touch. Thus each letter
// of a text is one part, with its holes.
func parts(p *path) [][]contour {
	var cs []contour
	i := 0
	for _, v := range p.verbs {
		n := [...]int{verbMove: 1, verbLine: 1, verbQuad: 2, verbCubic: 3, verbClose: 0}[v]
		if v == verbMove {
			cs = append(cs, contour{})
		}
		if v != verbClose {
			c := &cs[len(cs)-1]
			c.verbs = append(c.verbs, v)
			c.points = append(c.points, p.points[i:i+n]...)
		}
		i += n
	}
	var out [][]contour
	for _, c := range cs {
		if len(c.verbs) < 2 {
			continue
		}
		c.box = c.bounds()
		group := []contour{c}
		var rest [][]contour
		for _, g := range out {
			if touches(g, c.box) {
				group = append(g, group...)
			} else {
				rest = append(rest, g)
			}
		}
		out = append(rest, group)
	}
	return out
}

func touches(g []contour, b rect) bool {
	for _, c := range g {
		if c.box.left < b.right && b.left < c.box.right && c.box.top < b.bottom && b.top < c.box.bottom {
			return true
		}
	}
	return false
}

func shapeOf(cs []contour) (Shape, int, int) {
	left, top := cs[0].box.left, cs[0].box.top
	for _, c := range cs {
		left, top = min(left, c.box.left), min(top, c.box.top)
	}
	step := func(v float32) int { return int(math.Round(float64(v) * VectorUnit)) }
	var out []byte
	x, y := 0, 0
	for _, c := range cs {
		i := 0
		for k := 0; k < len(c.verbs); {
			v, n := c.verbs[k], 1
			for k+n < len(c.verbs) && c.verbs[k+n] == v && n < 32 {
				n++
			}
			k += n
			points := c.points[i : i+n*max(1, int(v))]
			i += len(points)
			wide := byte(0)
			d := make([]int, 0, 2*len(points))
			for _, p := range points {
				nx, ny := step(p.x-left), step(p.y-top)
				d = append(d, nx-x, ny-y)
				x, y = nx, ny
			}
			for _, a := range d {
				if a != int(int8(a)) {
					wide = 1
				}
			}
			out = append(out, byte(v)<<6|wide<<5|byte(n-1))
			for _, a := range d {
				out = append(out, byte(a))
				if wide == 1 {
					out = append(out, byte(a>>8))
				}
			}
		}
	}
	return Shape(out), step(left), step(top)
}

// strokeOutline gives the outline of a line with few points: one side, a cap,
// the other side back, a cap. strokePath gives many small parts that lie over
// each other, which is exact but large. A tight inner corner can be a little
// too dark here.
func strokeOutline(p *path, st strokeStyle) *path {
	r := float64(st.width) / 2
	if r <= 0 {
		return nil
	}
	out := newPathBuilder()
	for _, segs := range pieces(p) {
		n := len(segs)
		if n == 0 {
			continue
		}
		closed := segs[n-1].to.sub(segs[0].from).len() < 1e-3
		back := make([]segment, n)
		for i, s := range segs {
			back[n-1-i] = segment{s.to, s.ctl, s.from}
		}
		o := outliner{b: out, r: r, st: st}
		o.side(segs, closed)
		if closed {
			out.close()
			o.started = false
		} else {
			o.cap(segs[n-1].to, segs[n-1].end(), st.cap)
		}
		o.side(back, closed)
		if !closed {
			o.cap(segs[0].from, back[n-1].end(), st.cap)
		}
		out.close()
	}
	return out.finish()
}

// segment is a quadratic curve that turns less than 50 degrees. A line has its
// control point in the middle.
type segment struct{ from, ctl, to vec }

func (s segment) start() vec { return s.ctl.sub(s.from).unit() }
func (s segment) end() vec   { return s.to.sub(s.ctl).unit() }

func (a vec) unit() vec {
	if l := a.len(); l > 0 {
		return a.scale(1 / l)
	}
	return vec{1, 0}
}
func (a vec) left() vec { return vec{a.y, -a.x} }

func pieces(p *path) [][]segment {
	var out [][]segment
	var at, first vec
	add := func(s segment) {
		if s.to.sub(s.from).len() > 1e-4 {
			out[len(out)-1] = append(out[len(out)-1], s)
		}
	}
	line := func(to vec) { add(segment{at, at.add(to).scale(0.5), to}) }
	i := 0
	next := func() vec {
		q := p.points[i]
		i++
		return vec{float64(q.x), float64(q.y)}
	}
	for _, v := range p.verbs {
		switch v {
		case verbMove:
			at = next()
			first = at
			out = append(out, nil)
		case verbLine:
			to := next()
			line(to)
			at = to
		case verbClose:
			line(first)
			at = first
		default:
			c, d := next(), next()
			to := d
			if v == verbQuad { // as a cubic
				c, d = at.add(c.scale(2)).scale(1.0/3), d.add(c.scale(2)).scale(1.0/3)
			} else {
				to = next()
			}
			cubicSegments([4]vec{at, c, d, to}, 0, add)
			at = to
		}
	}
	return out
}

func cubicSegments(c [4]vec, depth int, add func(segment)) {
	a, b := c[1].sub(c[0]), c[3].sub(c[2])
	if a.len() < 1e-6 {
		a = c[2].sub(c[0])
	}
	if b.len() < 1e-6 {
		b = c[3].sub(c[1])
	}
	turn := math.Abs(math.Atan2(a.cross(b), a.dot(b)))
	if depth < 6 && (turn > 0.8 || depth == 0 && turn < 0.8 && c[2].sub(c[1]).len() > 0 && math.Abs(a.unit().cross(c[2].sub(c[0]).unit())) > 0.4) {
		m := c[1].add(c[2]).scale(0.5)
		p, s := c[0].add(c[1]).scale(0.5), c[2].add(c[3]).scale(0.5)
		q, t := p.add(m).scale(0.5), m.add(s).scale(0.5)
		mid := q.add(t).scale(0.5)
		cubicSegments([4]vec{c[0], p, q, mid}, depth+1, add)
		cubicSegments([4]vec{mid, t, s, c[3]}, depth+1, add)
		return
	}
	add(segment{c[0], c[1].add(c[2]).scale(0.75).sub(c[0].add(c[3]).scale(0.25)), c[3]})
}

type outliner struct {
	b       *pathBuilder
	r       float64
	st      strokeStyle
	started bool
	at      vec
}

func (o *outliner) line(p vec) {
	if !o.started {
		o.b.moveTo(float32(p.x), float32(p.y))
		o.started = true
	} else if p.sub(o.at).len() > 1e-3 {
		o.b.lineTo(float32(p.x), float32(p.y))
	}
	o.at = p
}

func (o *outliner) quad(c, p vec) {
	o.b.quadTo(float32(c.x), float32(c.y), float32(p.x), float32(p.y))
	o.at = p
}

// side draws the left side of the segments.
func (o *outliner) side(segs []segment, closed bool) {
	for i, s := range segs {
		u, w := s.start(), s.end()
		if i > 0 {
			o.join(s.from, segs[i-1].end(), u)
		}
		o.line(s.from.add(u.left().scale(o.r)))
		end := s.to.add(w.left().scale(o.r))
		if turn := u.cross(w); math.Abs(turn) < 1e-3 {
			o.line(end)
		} else {
			// The control point of the side moves by the normal in the middle.
			n := u.left().add(w.left()).unit()
			o.quad(s.ctl.add(n.scale(o.r/n.dot(u.left()))), end)
		}
	}
	if closed {
		o.join(segs[0].from, segs[len(segs)-1].end(), segs[0].start())
	}
}

// join goes round the corner at p, from the way u to the way w.
func (o *outliner) join(p, u, w vec) {
	turn := math.Atan2(u.cross(w), u.dot(w))
	if turn < 0.05 { // straight, or this side is the inner one
		o.line(p.add(w.left().scale(o.r)))
		return
	}
	cos := math.Cos(turn / 2)
	switch {
	case o.st.join == joinRound:
		o.arc(p, u.left(), turn)
	case o.st.join == joinMiter && 1/cos <= float64(o.st.miterLimit):
		o.line(p.add(u.left().add(w.left()).unit().scale(o.r / cos)))
	}
	o.line(p.add(w.left().scale(o.r)))
}

func (o *outliner) cap(p, way vec, c lineCap) {
	from := way.left()
	switch c {
	case capRound:
		o.arc(p, from, math.Pi)
	case capSquare:
		o.line(p.add(from.add(way).scale(o.r)))
		o.line(p.add(way.sub(from).scale(o.r)))
	}
	o.line(p.sub(from.scale(o.r)))
}

// arc goes clockwise round p, from the way n, in quads of 45 degrees at most.
func (o *outliner) arc(p, n vec, turn float64) {
	k := int(math.Ceil(turn / (math.Pi / 4)))
	step := turn / float64(k)
	rot := func(v vec, a float64) vec {
		s, c := math.Sincos(a)
		return vec{v.x*c - v.y*s, v.x*s + v.y*c}
	}
	for range k {
		c := rot(n, step/2).scale(o.r / math.Cos(step/2))
		n = rot(n, step)
		o.quad(p.add(c), p.add(n.scale(o.r)))
	}
}
