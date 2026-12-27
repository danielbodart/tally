package raster

import "math"

// The stroker. tiny-skia uses Skia's stroker, which offsets each curve
// with quads. This stroker gives the same shape in a simpler way: it
// cuts curves into short lines, and gives each line a rectangle, each
// round join and cap a circle, and each miter join a wedge. All parts
// turn the same way, so the non-zero fill of the parts is their union:
// the area that a pen of the stroke width covers. The curves are cut so
// finely (0.1 device pixel of error at most) that the edge pixels are
// within a few levels of resvg's.

type lineCap uint8

const (
	capButt lineCap = iota
	capRound
	capSquare
)

type lineJoin uint8

const (
	joinMiter lineJoin = iota
	joinRound
	joinBevel
)

type strokeStyle struct {
	width      float32
	cap        lineCap
	join       lineJoin
	miterLimit float32
}

type vec struct{ x, y float64 }

func (a vec) add(b vec) vec       { return vec{a.x + b.x, a.y + b.y} }
func (a vec) sub(b vec) vec       { return vec{a.x - b.x, a.y - b.y} }
func (a vec) scale(s float64) vec { return vec{a.x * s, a.y * s} }
func (a vec) len() float64        { return math.Hypot(a.x, a.y) }
func (a vec) cross(b vec) float64 { return a.x*b.y - a.y*b.x }
func (a vec) dot(b vec) float64   { return a.x*b.x + a.y*b.y }

// strokePath gives the outline of the stroke of p. devScale is the
// scale from path units to device pixels, for the flattening.
func strokePath(p *path, st strokeStyle, devScale float64) *path {
	r := float64(st.width) / 2
	if r <= 0 {
		return nil
	}
	tol := 0.01 / devScale
	out := newPathBuilder()
	for _, sp := range subpaths(p, tol) {
		strokePolyline(out, sp.pts, sp.joints, sp.closed, r, st, tol)
	}
	return out.finish()
}

type polyline struct {
	pts []vec
	// joints marks the points that end a segment of the source path.
	// Joins are drawn there with the join of the style; the points
	// inside a curve get round joins.
	joints []bool
	closed bool
}

func toVec(p point) vec { return vec{float64(p.x), float64(p.y)} }

// subpaths flattens a path into polylines.
func subpaths(p *path, tol float64) []polyline {
	var out []polyline
	var cur *polyline
	add := func(v vec, joint bool) {
		n := len(cur.pts)
		if n > 0 && cur.pts[n-1] == v {
			cur.joints[n-1] = cur.joints[n-1] || joint
			return
		}
		cur.pts = append(cur.pts, v)
		cur.joints = append(cur.joints, joint)
	}
	pi := 0
	for _, vb := range p.verbs {
		switch vb {
		case verbMove:
			out = append(out, polyline{})
			cur = &out[len(out)-1]
			add(toVec(p.points[pi]), true)
			pi++
		case verbLine:
			add(toVec(p.points[pi]), true)
			pi++
		case verbQuad:
			p0, p1, p2 := toVec(p.points[pi-1]), toVec(p.points[pi]), toVec(p.points[pi+1])
			n := segments(p1.sub(p0).len()+p2.sub(p1).len(), p0.sub(p1.scale(2)).add(p2).len(), tol)
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				add(p0.scale(u*u).add(p1.scale(2*u*t)).add(p2.scale(t*t)), i == n)
			}
			pi += 2
		case verbCubic:
			p0, p1, p2, p3 := toVec(p.points[pi-1]), toVec(p.points[pi]), toVec(p.points[pi+1]), toVec(p.points[pi+2])
			dd := math.Max(p0.sub(p1.scale(2)).add(p2).len(), p1.sub(p2.scale(2)).add(p3).len())
			n := segments(p1.sub(p0).len()+p2.sub(p1).len()+p3.sub(p2).len(), dd*1.5, tol)
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				v := p0.scale(u * u * u).add(p1.scale(3 * u * u * t)).add(p2.scale(3 * u * t * t)).add(p3.scale(t * t * t))
				add(v, i == n)
			}
			pi += 3
		case verbClose:
			if cur != nil {
				cur.closed = true
			}
		}
	}
	return out
}

// segments gives the number of lines for a curve: enough to keep the
// error (the second difference over 8) under tol.
func segments(length, dd, tol float64) int {
	n := int(math.Ceil(math.Sqrt(dd / (8 * tol))))
	n = max(n, int(math.Ceil(length/(tol*40))), 1)
	return min(n, 500)
}

// ccw makes a polygon turn one way (positive area in y-down device
// space), so that all stroke parts add up.
func emitPolygon(b *pathBuilder, pts []vec) {
	area := 0.0
	for i := range pts {
		j := (i + 1) % len(pts)
		area += pts[i].cross(pts[j])
	}
	if area == 0 {
		return
	}
	if area < 0 {
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
	}
	b.moveTo(float32(pts[0].x), float32(pts[0].y))
	for _, p := range pts[1:] {
		b.lineTo(float32(p.x), float32(p.y))
	}
	b.close()
}

// emitCircle adds a circle with the same turn as emitPolygon, as four
// cubics.
func emitCircle(b *pathBuilder, c vec, r float64) {
	const k = 0.5522847498307936
	kr := k * r
	f := func(x, y float64) (float32, float32) { return float32(c.x + x), float32(c.y + y) }
	x, y := f(r, 0)
	b.moveTo(x, y)
	// Positive area in y-down space: from +x to +y.
	x1, y1 := f(r, kr)
	x2, y2 := f(kr, r)
	x3, y3 := f(0, r)
	b.cubicTo(x1, y1, x2, y2, x3, y3)
	x1, y1 = f(-kr, r)
	x2, y2 = f(-r, kr)
	x3, y3 = f(-r, 0)
	b.cubicTo(x1, y1, x2, y2, x3, y3)
	x1, y1 = f(-r, -kr)
	x2, y2 = f(-kr, -r)
	x3, y3 = f(0, -r)
	b.cubicTo(x1, y1, x2, y2, x3, y3)
	x1, y1 = f(kr, -r)
	x2, y2 = f(r, -kr)
	x3, y3 = f(r, 0)
	b.cubicTo(x1, y1, x2, y2, x3, y3)
	b.close()
}

func strokePolyline(b *pathBuilder, pts []vec, joints []bool, closed bool, r float64, st strokeStyle, tol float64) {
	n := len(pts)
	if closed && n > 1 && pts[0] == pts[n-1] {
		pts = pts[:n-1]
		joints = joints[:n-1]
		joints[0] = true
		n--
	}
	if n < 2 {
		if n == 1 && !closed && st.cap != capButt {
			// A zero-length subpath with a cap: Skia draws a dot or a square.
			if st.cap == capRound {
				emitCircle(b, pts[0], r)
			} else {
				p := pts[0]
				emitPolygon(b, []vec{{p.x - r, p.y - r}, {p.x + r, p.y - r}, {p.x + r, p.y + r}, {p.x - r, p.y + r}})
			}
		}
		return
	}
	segs := n - 1
	if closed {
		segs = n
	}
	normal := func(i int) (vec, vec) {
		a, c := pts[i], pts[(i+1)%n]
		d := c.sub(a)
		l := d.len()
		u := d.scale(1 / l)
		return u, vec{-u.y * r, u.x * r}
	}
	for i := 0; i < segs; i++ {
		a, c := pts[i], pts[(i+1)%n]
		_, nv := normal(i)
		emitPolygon(b, []vec{a.add(nv), c.add(nv), c.sub(nv), a.sub(nv)})
	}
	// Joins.
	for i := 0; i < n; i++ {
		if !closed && (i == 0 || i == n-1) {
			continue
		}
		prev := (i - 1 + n) % n
		u0, n0 := normal(prev)
		u1, n1 := normal(i)
		p := pts[i]
		turn := u0.cross(u1)
		if math.Abs(turn) < 1e-12 && u0.dot(u1) > 0 {
			continue
		}
		join := st.join
		if !joints[i] {
			join = joinRound
		}
		switch join {
		case joinRound:
			emitCircle(b, p, r)
		case joinBevel, joinMiter:
			// The outer side is left of the turn.
			var a, c vec
			if turn > 0 {
				a, c = p.sub(n0), p.sub(n1)
			} else {
				a, c = p.add(n0), p.add(n1)
			}
			if join == joinMiter {
				cosTheta := u0.dot(u1)
				// The miter length over the width is 1/sin(half the angle).
				sinHalf := math.Sqrt((1 - cosTheta) / 2)
				if sinHalf > 0 && 1/math.Sqrt((1+cosTheta)/2) <= float64(st.miterLimit) {
					mid := a.add(c).scale(0.5).sub(p)
					l := mid.len()
					if l > 0 {
						ml := r / math.Sqrt((1+cosTheta)/2)
						m := p.add(mid.scale(ml / l))
						emitPolygon(b, []vec{p, a, m, c})
						continue
					}
				}
			}
			emitPolygon(b, []vec{p, a, c})
		}
	}
	if closed {
		return
	}
	// Caps.
	for _, end := range []int{0, n - 1} {
		p := pts[end]
		var u vec
		if end == 0 {
			u, _ = normal(0)
			u = u.scale(-1)
		} else {
			u, _ = normal(n - 2)
		}
		switch st.cap {
		case capRound:
			emitCircle(b, p, r)
		case capSquare:
			nv := vec{-u.y * r, u.x * r}
			e := p.add(u.scale(r))
			emitPolygon(b, []vec{p.add(nv), e.add(nv), e.sub(nv), p.sub(nv)})
		}
	}
}
