package raster

import "math"

// The geometry of the rasteriser. It works in float32, as tiny-skia
// does, so that the points that reach the scan converter are the same.

type point struct{ x, y float32 }

// transform is an affine transform, as tiny-skia's Transform:
// x' = sx*x + kx*y + tx, y' = ky*x + sy*y + ty.
type transform struct {
	sx, ky, kx, sy, tx, ty float32
}

var identity = transform{sx: 1, sy: 1}

func translate(x, y float32) transform { return transform{sx: 1, sy: 1, tx: x, ty: y} }
func scale(x, y float32) transform     { return transform{sx: x, sy: y} }

func (t transform) isIdentity() bool { return t == identity }

func (t transform) isTranslate() bool {
	return t.sx == 1 && t.sy == 1 && t.kx == 0 && t.ky == 0
}

func (t transform) isScaleTranslate() bool { return t.kx == 0 && t.ky == 0 }

// preConcat gives t * o: o is applied first.
func (t transform) preConcat(o transform) transform { return concat(t, o) }

// postConcat gives o * t: t is applied first.
func (t transform) postConcat(o transform) transform { return concat(o, t) }

func (t transform) preTranslate(x, y float32) transform { return t.preConcat(translate(x, y)) }
func (t transform) preScale(x, y float32) transform     { return t.preConcat(scale(x, y)) }

// concat is tiny-skia's concat(a, b): b is applied first.
func concat(a, b transform) transform {
	if a.isIdentity() {
		return b
	}
	if b.isIdentity() {
		return a
	}
	if a.kx == 0 && a.ky == 0 && b.kx == 0 && b.ky == 0 {
		return transform{
			sx: a.sx * b.sx, sy: a.sy * b.sy,
			tx: mul(a.sx, b.tx) + a.tx, ty: mul(a.sy, b.ty) + a.ty,
		}
	}
	return transform{
		sx: mulAddMul(a.sx, b.sx, a.kx, b.ky),
		ky: mulAddMul(a.ky, b.sx, a.sy, b.ky),
		kx: mulAddMul(a.sx, b.kx, a.kx, b.sy),
		sy: mulAddMul(a.ky, b.kx, a.sy, b.sy),
		tx: mulAddMul(a.sx, b.tx, a.kx, b.ty) + a.tx,
		ty: mulAddMul(a.ky, b.tx, a.sy, b.ty) + a.ty,
	}
}

func mulAddMul(a, b, c, d float32) float32 {
	return float32(float64(a)*float64(b) + float64(c)*float64(d))
}

// mapPoint maps a point as tiny-skia's map_points does.
func (t transform) mapPoint(p point) point {
	switch {
	case t.isIdentity():
		return p
	case t.isTranslate():
		return point{p.x + t.tx, p.y + t.ty}
	case t.isScaleTranslate():
		return point{mul(p.x, t.sx) + t.tx, mul(p.y, t.sy) + t.ty}
	}
	return point{mul(p.x, t.sx) + mul(p.y, t.kx) + t.tx, mul(p.x, t.ky) + mul(p.y, t.sy) + t.ty}
}

// invert gives the inverse transform, as tiny-skia computes it.
func (t transform) invert() (transform, bool) {
	if t.isIdentity() {
		return t, true
	}
	if t.isScaleTranslate() {
		if t.sx != 1 || t.sy != 1 {
			ix, iy := 1/t.sx, 1/t.sy
			return transform{sx: ix, sy: iy, tx: mul(-t.tx, ix), ty: mul(-t.ty, iy)}, true
		}
		return translate(-t.tx, -t.ty), true
	}
	det := float64(t.sx)*float64(t.sy) - float64(t.kx)*float64(t.ky)
	const nearlyZero = 1.0 / (1 << 12)
	if math.Abs(float64(float32(det))) <= nearlyZero*nearlyZero*nearlyZero {
		return transform{}, false
	}
	inv := 1 / det
	cross := func(a, b, c, d float32) float32 {
		return float32((float64(a)*float64(b) - float64(c)*float64(d)) * inv)
	}
	return transform{
		sx: float32(float64(t.sy) * inv),
		ky: float32(-float64(t.ky) * inv),
		kx: float32(-float64(t.kx) * inv),
		sy: float32(float64(t.sx) * inv),
		tx: cross(t.kx, t.ty, t.sy, t.tx),
		ty: cross(t.ky, t.tx, t.sx, t.ty),
	}, true
}

// mul is a float32 product that the compiler may not fuse with an add.
func mul(a, b float32) float32 { return float32(a * b) }

type verb uint8

const (
	verbMove verb = iota
	verbLine
	verbQuad
	verbCubic
	verbClose
)

// path is a tiny-skia path: verbs and their points.
type path struct {
	verbs  []verb
	points []point
}

// pathBuilder builds a path as tiny-skia's PathBuilder does.
type pathBuilder struct {
	p              path
	lastMoveTo     int
	moveToRequired bool
}

func newPathBuilder() *pathBuilder { return &pathBuilder{moveToRequired: true} }

func (b *pathBuilder) moveTo(x, y float32) {
	if n := len(b.p.verbs); n > 0 && b.p.verbs[n-1] == verbMove {
		b.p.points[len(b.p.points)-1] = point{x, y}
		return
	}
	b.lastMoveTo = len(b.p.points)
	b.moveToRequired = false
	b.p.verbs = append(b.p.verbs, verbMove)
	b.p.points = append(b.p.points, point{x, y})
}

func (b *pathBuilder) injectMoveTo() {
	if b.moveToRequired {
		if b.lastMoveTo < len(b.p.points) {
			p := b.p.points[b.lastMoveTo]
			b.moveTo(p.x, p.y)
		} else {
			b.moveTo(0, 0)
		}
	}
}

func (b *pathBuilder) lineTo(x, y float32) {
	b.injectMoveTo()
	b.p.verbs = append(b.p.verbs, verbLine)
	b.p.points = append(b.p.points, point{x, y})
}

func (b *pathBuilder) quadTo(x1, y1, x, y float32) {
	b.injectMoveTo()
	b.p.verbs = append(b.p.verbs, verbQuad)
	b.p.points = append(b.p.points, point{x1, y1}, point{x, y})
}

func (b *pathBuilder) cubicTo(x1, y1, x2, y2, x, y float32) {
	b.injectMoveTo()
	b.p.verbs = append(b.p.verbs, verbCubic)
	b.p.points = append(b.p.points, point{x1, y1}, point{x2, y2}, point{x, y})
}

func (b *pathBuilder) close() {
	if n := len(b.p.verbs); n > 0 && b.p.verbs[n-1] != verbClose {
		b.p.verbs = append(b.p.verbs, verbClose)
	}
	b.moveToRequired = true
}

func (b *pathBuilder) lastPoint() (point, bool) {
	if len(b.p.points) == 0 {
		return point{}, false
	}
	return b.p.points[len(b.p.points)-1], true
}

// pushPath appends the verbs and points of o.
func (b *pathBuilder) pushPath(o *path) {
	b.lastMoveTo = len(b.p.points)
	b.p.verbs = append(b.p.verbs, o.verbs...)
	b.p.points = append(b.p.points, o.points...)
}

// finish gives the path, or nil if it is empty or only a move.
func (b *pathBuilder) finish() *path {
	if len(b.p.verbs) <= 1 {
		return nil
	}
	p := b.p
	return &p
}

// rectPath is tiny-skia's PathBuilder::from_rect.
func rectPath(x, y, w, h float32) *path {
	r, bt := x+w, y+h
	return &path{
		verbs:  []verb{verbMove, verbLine, verbLine, verbLine, verbClose},
		points: []point{{x, y}, {r, y}, {r, bt}, {x, bt}},
	}
}

func (p *path) transform(t transform) *path {
	q := &path{verbs: p.verbs, points: make([]point, len(p.points))}
	for i, pt := range p.points {
		q.points[i] = t.mapPoint(pt)
	}
	return q
}

type rect struct{ left, top, right, bottom float32 }

func (r rect) width() float32  { return r.right - r.left }
func (r rect) height() float32 { return r.bottom - r.top }

// bounds gives the bounds of all points, control points too.
func (p *path) bounds() rect {
	if len(p.points) == 0 {
		return rect{}
	}
	b := rect{p.points[0].x, p.points[0].y, p.points[0].x, p.points[0].y}
	for _, pt := range p.points[1:] {
		b.left = min(b.left, pt.x)
		b.top = min(b.top, pt.y)
		b.right = max(b.right, pt.x)
		b.bottom = max(b.bottom, pt.y)
	}
	return b
}

func (r rect) transform(t transform) rect {
	pts := []point{{r.left, r.top}, {r.right, r.top}, {r.right, r.bottom}, {r.left, r.bottom}}
	p := &path{points: pts}
	return p.transform(t).bounds()
}
