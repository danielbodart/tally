package raster

// The anti-aliased scan converter. This is a port of tiny-skia 0.10
// (src/edge.rs, src/edge_builder.rs, src/scan/path.rs,
// src/scan/path_aa.rs, src/alpha_runs.rs and src/line_clipper.rs), which
// is itself a port of Skia's supersampling scan converter. Both are under
// the BSD 3-clause licence: see LICENSE-skia. The same fixed-point steps
// give the same coverage as resvg, so flat areas and most edges are the
// same to the bit.

import (
	"math"
	"sort"
)

// The supersampling: 4 x 4 samples for each pixel.
const (
	aaShift = 2
	aaScale = 1 << aaShift
	aaMask  = aaScale - 1
)

// blitter takes the coverage of a fill.
type blitter interface {
	// blitH covers w pixels from x on row y fully.
	blitH(x, y, w int)
	// blitAlpha covers one pixel partly, with alpha 1..254.
	blitAlpha(x, y int, alpha uint8)
}

// Fixed-point helpers (fixed_point.rs).

func leftShift(v int32, s uint) int32 { return int32(uint32(v) << s) }

func fdot6Round(n int32) int32 { return (n + 32) >> 6 }

func fdot6ToFixed(n int32) int32 { return leftShift(n, 10) }

func fdot6Div(a, b int32) int32 {
	if a >= math.MinInt16 && a <= math.MaxInt16 {
		return leftShift(a, 16) / b
	}
	v := (int64(a) << 16) / int64(b)
	return int32(max(math.MinInt32, min(math.MaxInt32, v)))
}

func fixedMul(a, b int32) int32 { return int32((int64(a) * int64(b)) >> 16) }

func fixedRound(x int32) int32 { return (x + 1<<15) >> 16 }

// Edges (edge.rs).

type edgeKind uint8

const (
	edgeLine edgeKind = iota
	edgeQuad
	edgeCubic
)

type edge struct {
	kind          edgeKind
	prev, next    int
	x, dx         int32
	firstY        int32
	lastY         int32
	winding       int8
	curveCount    int8
	curveShift    uint8
	dshift        uint8
	cx, cy        int32 // also qx, qy
	cdx, cdy      int32 // also qdx, qdy
	cddx, cddy    int32 // also qddx, qddy
	cdddx, cdddy  int32
	lastX, lastY2 int32 // q_last / c_last
}

func toDot6(v float32, scale float32) int32 { return int32(v * scale) }

func newLineEdge(p0, p1 point, shift uint) (edge, bool) {
	scale := float32(int(1) << (shift + 6))
	x0, y0 := toDot6(p0.x, scale), toDot6(p0.y, scale)
	x1, y1 := toDot6(p1.x, scale), toDot6(p1.y, scale)
	winding := int8(1)
	if y0 > y1 {
		x0, x1 = x1, x0
		y0, y1 = y1, y0
		winding = -1
	}
	top, bottom := fdot6Round(y0), fdot6Round(y1)
	if top == bottom {
		return edge{}, false
	}
	slope := fdot6Div(x1-x0, y1-y0)
	dy := computeDy(top, y0)
	return edge{
		kind: edgeLine, x: fdot6ToFixed(x0 + fixedMul(slope, dy)), dx: slope,
		firstY: top, lastY: bottom - 1, winding: winding,
	}, true
}

// update sets the line part from two FDot16 points.
func (e *edge) update(x0, y0, x1, y1 int32) bool {
	y0 >>= 10
	y1 >>= 10
	top, bottom := fdot6Round(y0), fdot6Round(y1)
	if top == bottom {
		return false
	}
	x0 >>= 10
	x1 >>= 10
	slope := fdot6Div(x1-x0, y1-y0)
	dy := computeDy(top, y0)
	e.x = fdot6ToFixed(x0 + fixedMul(slope, dy))
	e.dx = slope
	e.firstY = top
	e.lastY = bottom - 1
	return true
}

const maxCoeffShift = 6

func newQuadEdge(pts []point, shift uint) (edge, bool) {
	scale := float32(int(1) << (shift + 6))
	x0, y0 := toDot6(pts[0].x, scale), toDot6(pts[0].y, scale)
	x1, y1 := toDot6(pts[1].x, scale), toDot6(pts[1].y, scale)
	x2, y2 := toDot6(pts[2].x, scale), toDot6(pts[2].y, scale)
	winding := int8(1)
	if y0 > y2 {
		x0, x2 = x2, x0
		y0, y2 = y2, y0
		winding = -1
	}
	if fdot6Round(y0) == fdot6Round(y2) {
		return edge{}, false
	}
	s := diffToShift((leftShift(x1, 1)-x0-x2)>>2, (leftShift(y1, 1)-y0-y2)>>2, int32(shift))
	if s == 0 {
		s = 1
	} else if s > maxCoeffShift {
		s = maxCoeffShift
	}
	e := edge{kind: edgeQuad, winding: winding, curveCount: int8(1 << s), curveShift: uint8(s - 1)}
	a := leftShift(x0-x1-x1+x2, 16-6-1)
	b := fdot6ToFixed(x1 - x0)
	e.cx = fdot6ToFixed(x0)
	e.cdx = b + (a >> s)
	e.cddx = a >> (s - 1)
	a = leftShift(y0-y1-y1+y2, 16-6-1)
	b = fdot6ToFixed(y1 - y0)
	e.cy = fdot6ToFixed(y0)
	e.cdy = b + (a >> s)
	e.cddy = a >> (s - 1)
	e.lastX = fdot6ToFixed(x2)
	e.lastY2 = fdot6ToFixed(y2)
	if !e.quadUpdate() {
		return edge{}, false
	}
	return e, true
}

func (e *edge) quadUpdate() bool {
	count := e.curveCount
	oldx, oldy := e.cx, e.cy
	dx, dy := e.cdx, e.cdy
	shift := e.curveShift
	var newx, newy int32
	var success bool
	for {
		count--
		if count > 0 {
			newx = oldx + (dx >> shift)
			dx += e.cddx
			newy = oldy + (dy >> shift)
			dy += e.cddy
		} else {
			newx, newy = e.lastX, e.lastY2
		}
		success = e.update(oldx, oldy, newx, newy)
		oldx, oldy = newx, newy
		if count == 0 || success {
			break
		}
	}
	e.cx, e.cy = newx, newy
	e.cdx, e.cdy = dx, dy
	e.curveCount = count
	return success
}

func newCubicEdge(pts []point, shift uint) (edge, bool) {
	scale := float32(int(1) << (shift + 6))
	x0, y0 := toDot6(pts[0].x, scale), toDot6(pts[0].y, scale)
	x1, y1 := toDot6(pts[1].x, scale), toDot6(pts[1].y, scale)
	x2, y2 := toDot6(pts[2].x, scale), toDot6(pts[2].y, scale)
	x3, y3 := toDot6(pts[3].x, scale), toDot6(pts[3].y, scale)
	winding := int8(1)
	if y0 > y3 {
		x0, x3 = x3, x0
		x1, x2 = x2, x1
		y0, y3 = y3, y0
		y1, y2 = y2, y1
		winding = -1
	}
	if fdot6Round(y0) == fdot6Round(y3) {
		return edge{}, false
	}
	s := diffToShift(cubicDeltaFromLine(x0, x1, x2, x3), cubicDeltaFromLine(y0, y1, y2, y3), 2) + 1
	if s > maxCoeffShift {
		s = maxCoeffShift
	}
	upShift := int32(6)
	downShift := s + upShift - 10
	if downShift < 0 {
		downShift = 0
		upShift = 10 - s
	}
	e := edge{kind: edgeCubic, winding: winding, curveCount: int8(leftShift(-1, uint(s))), curveShift: uint8(s), dshift: uint8(downShift)}
	us := uint(upShift)
	b := leftShift(3*(x1-x0), us)
	c := leftShift(3*(x0-x1-x1+x2), us)
	d := leftShift(x3+3*(x1-x2)-x0, us)
	e.cx = fdot6ToFixed(x0)
	e.cdx = b + (c >> s) + (d >> (2 * s))
	e.cddx = 2*c + ((3 * d) >> (s - 1))
	e.cdddx = (3 * d) >> (s - 1)
	b = leftShift(3*(y1-y0), us)
	c = leftShift(3*(y0-y1-y1+y2), us)
	d = leftShift(y3+3*(y1-y2)-y0, us)
	e.cy = fdot6ToFixed(y0)
	e.cdy = b + (c >> s) + (d >> (2 * s))
	e.cddy = 2*c + ((3 * d) >> (s - 1))
	e.cdddy = (3 * d) >> (s - 1)
	e.lastX = fdot6ToFixed(x3)
	e.lastY2 = fdot6ToFixed(y3)
	if !e.cubicUpdate() {
		return edge{}, false
	}
	return e, true
}

func (e *edge) cubicUpdate() bool {
	count := e.curveCount
	oldx, oldy := e.cx, e.cy
	ddshift, dshift := e.curveShift, e.dshift
	var newx, newy int32
	var success bool
	for {
		count++
		if count < 0 {
			newx = oldx + (e.cdx >> dshift)
			e.cdx += e.cddx >> ddshift
			e.cddx += e.cdddx
			newy = oldy + (e.cdy >> dshift)
			e.cdy += e.cddy >> ddshift
			e.cddy += e.cdddy
		} else {
			newx, newy = e.lastX, e.lastY2
		}
		if newy < oldy {
			newy = oldy
		}
		success = e.update(oldx, oldy, newx, newy)
		oldx, oldy = newx, newy
		if count == 0 || success {
			break
		}
	}
	e.cx, e.cy = newx, newy
	e.curveCount = count
	return success
}

func computeDy(top, y0 int32) int32 { return leftShift(top, 6) + 32 - y0 }

func diffToShift(dx, dy, shiftAA int32) int32 {
	dist := cheapDistance(dx, dy)
	dist = (dist + (1 << 4)) >> (3 + shiftAA)
	return (32 - int32(leadingZeros32(uint32(dist)))) >> 1
}

func leadingZeros32(v uint32) int {
	n := 0
	for i := 31; i >= 0; i-- {
		if v&(1<<uint(i)) != 0 {
			return n
		}
		n++
	}
	return 32
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func cheapDistance(dx, dy int32) int32 {
	dx, dy = abs32(dx), abs32(dy)
	if dx > dy {
		return dx + (dy >> 1)
	}
	return dy + (dx >> 1)
}

func cubicDeltaFromLine(a, b, c, d int32) int32 {
	oneThird := ((a*8 - b*15 + 6*c + d) * 19) >> 9
	twoThird := ((a + 6*b - c*15 + d*8) * 19) >> 9
	return max(abs32(oneThird), abs32(twoThird))
}

// Curve chopping (path_geometry.rs of tiny-skia and tiny-skia-path).

func interp(a, b, t float32) float32 { return a + mul(b-a, t) }

func interpPoint(a, b point, t float32) point { return point{interp(a.x, b.x, t), interp(a.y, b.y, t)} }

func validUnitDivide(numer, denom float32) (float32, bool) {
	if numer < 0 {
		numer, denom = -numer, -denom
	}
	if denom == 0 || numer == 0 || numer >= denom {
		return 0, false
	}
	r := numer / denom
	if !(r > 0 && r < 1) {
		return 0, false
	}
	return r, true
}

func chopQuadAt(src []point, t float32, dst []point) {
	p01 := interpPoint(src[0], src[1], t)
	p12 := interpPoint(src[1], src[2], t)
	dst[0] = src[0]
	dst[1] = p01
	dst[2] = interpPoint(p01, p12, t)
	dst[3] = p12
	dst[4] = src[2]
}

func isNotMonotonic(a, b, c float32) bool {
	ab := a - b
	bc := b - c
	if ab < 0 {
		bc = -bc
	}
	return ab == 0 || bc < 0
}

func abs(v float32) float32 { return float32(math.Abs(float64(v))) }

// chopQuadAtYExtrema splits a quad into parts monotonic in y.
func chopQuadAtYExtrema(src []point, dst []point) int {
	a, b, c := src[0].y, src[1].y, src[2].y
	if isNotMonotonic(a, b, c) {
		if t, ok := validUnitDivide(a-b, a-b-b+c); ok {
			chopQuadAt(src, t, dst)
			dst[1].y = dst[2].y
			dst[3].y = dst[2].y
			return 1
		}
		if abs(a-b) < abs(b-c) {
			b = a
		} else {
			b = c
		}
	}
	dst[0] = point{src[0].x, a}
	dst[1] = point{src[1].x, b}
	dst[2] = point{src[2].x, c}
	return 0
}

func findUnitQuadRoots(a, b, c float32, roots []float32) int {
	if a == 0 {
		if r, ok := validUnitDivide(-c, b); ok {
			roots[0] = r
			return 1
		}
		return 0
	}
	dr := float64(b)*float64(b) - 4*float64(a)*float64(c)
	if dr < 0 {
		return 0
	}
	r := float32(math.Sqrt(dr))
	if math.IsInf(float64(r), 0) || math.IsNaN(float64(r)) {
		return 0
	}
	var q float32
	if b < 0 {
		q = -(b - r) / 2
	} else {
		q = -(b + r) / 2
	}
	n := 0
	if v, ok := validUnitDivide(q, a); ok {
		roots[n] = v
		n++
	}
	if v, ok := validUnitDivide(c, q); ok {
		roots[n] = v
		n++
	}
	if n == 2 {
		if roots[0] > roots[1] {
			roots[0], roots[1] = roots[1], roots[0]
		} else if roots[0] == roots[1] {
			n--
		}
	}
	return n
}

func chopCubicAt2(src []point, t float32, dst []point) {
	ab := interpPoint(src[0], src[1], t)
	bc := interpPoint(src[1], src[2], t)
	cd := interpPoint(src[2], src[3], t)
	abc := interpPoint(ab, bc, t)
	bcd := interpPoint(bc, cd, t)
	abcd := interpPoint(abc, bcd, t)
	dst[0] = src[0]
	dst[1] = ab
	dst[2] = abc
	dst[3] = abcd
	dst[4] = bcd
	dst[5] = cd
	dst[6] = src[3]
}

func chopCubicAt(src []point, ts []float32, dst []point) {
	if len(ts) == 0 {
		copy(dst, src[:4])
		return
	}
	t := ts[0]
	var tmp [4]point
	s := src
	off := 0
	for i := range ts {
		chopCubicAt2(s, t, dst[off:])
		if i == len(ts)-1 {
			break
		}
		off += 3
		copy(tmp[:], dst[off:off+4])
		s = tmp[:]
		n, ok := validUnitDivide(ts[i+1]-ts[i], 1-ts[i])
		if !ok {
			dst[off+4] = s[3]
			dst[off+5] = s[3]
			dst[off+6] = s[3]
			break
		}
		t = n
	}
}

// chopCubicAtYExtrema splits a cubic into parts monotonic in y.
func chopCubicAtYExtrema(src []point, dst []point) int {
	a, b, c, d := src[0].y, src[1].y, src[2].y, src[3].y
	var roots [3]float32
	n := findUnitQuadRoots(d-a+3*(b-c), 2*(a-b-b+c), b-a, roots[:])
	chopCubicAt(src, roots[:n], dst)
	if n > 0 {
		dst[2].y = dst[3].y
		dst[4].y = dst[3].y
		if n == 2 {
			dst[5].y = dst[6].y
			dst[7].y = dst[6].y
		}
	}
	return n
}

// Edge building (edge_builder.rs).

type edgeBuilder struct {
	edges []edge
	shift uint
}

func (b *edgeBuilder) pushLine(p0, p1 point) {
	e, ok := newLineEdge(p0, p1, b.shift)
	if !ok {
		return
	}
	if e.dx == 0 && len(b.edges) > 0 {
		last := &b.edges[len(b.edges)-1]
		if last.kind == edgeLine {
			switch combineVertical(&e, last) {
			case combineTotal:
				b.edges = b.edges[:len(b.edges)-1]
				return
			case combinePartial:
				return
			}
		}
	}
	b.edges = append(b.edges, e)
}

func (b *edgeBuilder) pushQuad(pts []point) {
	if e, ok := newQuadEdge(pts, b.shift); ok {
		b.edges = append(b.edges, e)
	}
}

func (b *edgeBuilder) pushCubic(pts []point) {
	if e, ok := newCubicEdge(pts, b.shift); ok {
		b.edges = append(b.edges, e)
	}
}

const (
	combineNo = iota
	combinePartial
	combineTotal
)

func combineVertical(e, last *edge) int {
	if last.dx != 0 || e.x != last.x {
		return combineNo
	}
	if e.winding == last.winding {
		switch {
		case e.lastY+1 == last.firstY:
			last.firstY = e.firstY
			return combinePartial
		case e.firstY == last.lastY+1:
			last.lastY = e.lastY
			return combinePartial
		}
		return combineNo
	}
	if e.firstY == last.firstY {
		switch {
		case e.lastY == last.lastY:
			return combineTotal
		case e.lastY < last.lastY:
			last.firstY = e.lastY + 1
			return combinePartial
		default:
			last.firstY = last.lastY + 1
			last.lastY = e.lastY
			last.winding = e.winding
			return combinePartial
		}
	}
	if e.lastY == last.lastY {
		if e.firstY > last.firstY {
			last.lastY = e.firstY - 1
		} else {
			last.lastY = last.firstY - 1
			last.firstY = e.firstY
			last.winding = e.winding
		}
		return combinePartial
	}
	return combineNo
}

// forEachSegment calls the functions for each line and curve of a path,
// with the closing lines, as tiny-skia's PathEdgeIter gives them.
func forEachSegment(p *path, line func(p0, p1 point), quad func(pts []point), cubic func(pts []point)) {
	var moveTo point
	needsClose := false
	pi := 0
	closeLine := func() {
		needsClose = false
		line(p.points[pi-1], moveTo)
	}
	for _, v := range p.verbs {
		switch v {
		case verbMove:
			if needsClose {
				closeLine()
			}
			moveTo = p.points[pi]
			pi++
		case verbClose:
			if needsClose {
				closeLine()
			}
		case verbLine:
			needsClose = true
			line(p.points[pi-1], p.points[pi])
			pi++
		case verbQuad:
			needsClose = true
			quad(p.points[pi-1 : pi+2])
			pi += 2
		case verbCubic:
			needsClose = true
			cubic(p.points[pi-1 : pi+3])
			pi += 3
		}
	}
	if needsClose {
		closeLine()
	}
}

// buildEdges makes the edges of a path. With a clip, the segments are
// clipped to it first: lines exactly as tiny-skia does, curves as short
// lines (tally's shapes do not cross the canvas edge with curves).
func buildEdges(p *path, clip *rect, shift uint) []edge {
	b := &edgeBuilder{shift: shift}
	if clip != nil {
		c := *clip
		lineC := func(p0, p1 point) {
			pts := clipLine(p0, p1, c)
			for i := 0; i+1 < len(pts); i++ {
				b.pushLine(pts[i], pts[i+1])
			}
		}
		forEachSegment(p, lineC, func(pts []point) {
			flattenQuad(pts, lineC)
		}, func(pts []point) {
			flattenCubic(pts, lineC)
		})
	} else {
		forEachSegment(p, b.pushLine, func(pts []point) {
			var mono [5]point
			n := chopQuadAtYExtrema(pts, mono[:])
			for i := 0; i <= n; i++ {
				b.pushQuad(mono[i*2:])
			}
		}, func(pts []point) {
			var mono [10]point
			n := chopCubicAtYExtrema(pts, mono[:])
			for i := 0; i <= n; i++ {
				b.pushCubic(mono[i*3:])
			}
		})
	}
	if len(b.edges) < 2 {
		return nil
	}
	return b.edges
}

func flattenQuad(pts []point, line func(p0, p1 point)) {
	const n = 16
	prev := pts[0]
	for i := 1; i <= n; i++ {
		t := float32(i) / n
		a := interpPoint(pts[0], pts[1], t)
		b := interpPoint(pts[1], pts[2], t)
		p := interpPoint(a, b, t)
		if i == n {
			p = pts[2]
		}
		line(prev, p)
		prev = p
	}
}

func flattenCubic(pts []point, line func(p0, p1 point)) {
	const n = 24
	prev := pts[0]
	var tmp [7]point
	for i := 1; i <= n; i++ {
		t := float32(i) / n
		chopCubicAt2(pts, t, tmp[:])
		p := tmp[3]
		if i == n {
			p = pts[3]
		}
		line(prev, p)
		prev = p
	}
}

// clipLine is tiny-skia's line_clipper::clip: the line inside the clip
// rectangle, with the parts left or right of it moved onto its edge.
func clipLine(p0, p1 point, c rect) []point {
	src := [2]point{p0, p1}
	i0, i1 := 0, 1
	if !(src[0].y < src[1].y) {
		i0, i1 = 1, 0
	}
	if src[i1].y <= c.top || src[i0].y >= c.bottom {
		return nil
	}
	tmp := src
	if src[i0].y < c.top {
		tmp[i0] = point{sectWithHorizontal(src, c.top), c.top}
	}
	if tmp[i1].y > c.bottom {
		tmp[i1] = point{sectWithHorizontal(src, c.bottom), c.bottom}
	}
	reverse := false
	if src[0].x < src[1].x {
		i0, i1 = 0, 1
	} else {
		i0, i1 = 1, 0
		reverse = true
	}
	var res []point
	lines := 1
	switch {
	case tmp[i1].x <= c.left:
		tmp[0].x, tmp[1].x = c.left, c.left
		reverse = false
		res = tmp[:]
	case tmp[i0].x >= c.right:
		tmp[0].x, tmp[1].x = c.right, c.right
		reverse = false
		res = tmp[:]
	default:
		var st [4]point
		o := 0
		if tmp[i0].x < c.left {
			st[o] = point{c.left, tmp[i0].y}
			o++
			st[o] = point{c.left, sectClampWithVertical(tmp, c.left)}
		} else {
			st[o] = tmp[i0]
		}
		o++
		if tmp[i1].x > c.right {
			st[o] = point{c.right, sectClampWithVertical(tmp, c.right)}
			o++
			st[o] = point{c.right, tmp[i1].y}
		} else {
			st[o] = tmp[i1]
		}
		lines = o
		res = st[:]
	}
	out := make([]point, lines+1)
	if reverse {
		for i := 0; i <= lines; i++ {
			out[lines-i] = res[i]
		}
	} else {
		copy(out, res[:lines+1])
	}
	return out
}

const nearlyZero = 1.0 / (1 << 12)

func pinUnsorted(v, a, b float64) float64 {
	if a > b {
		a, b = b, a
	}
	return math.Max(a, math.Min(b, v))
}

func sectWithHorizontal(src [2]point, y float32) float32 {
	dy := src[1].y - src[0].y
	if abs(dy) <= nearlyZero {
		return (src[0].x + src[1].x) * 0.5
	}
	x0, y0, x1, y1 := float64(src[0].x), float64(src[0].y), float64(src[1].x), float64(src[1].y)
	return float32(pinUnsorted(x0+(float64(y)-y0)*(x1-x0)/(y1-y0), x0, x1))
}

func sectClampWithVertical(src [2]point, x float32) float32 {
	var y float32
	dx := src[1].x - src[0].x
	if abs(dx) <= nearlyZero {
		y = (src[0].y + src[1].y) * 0.5
	} else {
		x0, y0, x1, y1 := float64(src[0].x), float64(src[0].y), float64(src[1].x), float64(src[1].y)
		y = float32(y0 + (float64(x)-x0)*(y1-y0)/(x1-x0))
	}
	return float32(pinUnsorted(float64(y), float64(src[0].y), float64(src[1].y)))
}

// Walking the edges (scan/path.rs).

func fillEdges(edges []edge, startY, stopY, rightClip int32, b func(x, y, w int32)) {
	sort.SliceStable(edges, func(i, j int) bool {
		a, c := edges[i].firstY, edges[j].firstY
		if a == c {
			return edges[i].x < edges[j].x
		}
		return a < c
	})
	n := len(edges)
	list := make([]edge, 0, n+2)
	list = append(list, edge{prev: -1, next: 1, x: math.MinInt32, firstY: math.MinInt32})
	for i := range edges {
		e := edges[i]
		e.prev, e.next = i, i+2
		list = append(list, e)
	}
	list = append(list, edge{prev: n, next: -1, firstY: math.MaxInt32})

	currY := startY
	for {
		w := int32(0)
		left := int32(0)
		prevX := list[0].x
		ci := list[0].next
		for list[ci].firstY <= currY {
			x := fixedRound(list[ci].x)
			if w == 0 {
				left = x
			}
			w += int32(list[ci].winding)
			if w == 0 && x-left > 0 {
				b(left, currY, x-left)
			}
			next := list[ci].next
			e := &list[ci]
			if e.lastY == currY {
				switch e.kind {
				case edgeLine:
					removeEdge(ci, list)
				case edgeQuad:
					if e.curveCount > 0 && e.quadUpdate() {
						if e.x < prevX {
							backwardInsert(ci, list)
						} else {
							prevX = e.x
						}
					} else {
						removeEdge(ci, list)
					}
				case edgeCubic:
					if e.curveCount < 0 && e.cubicUpdate() {
						if e.x < prevX {
							backwardInsert(ci, list)
						} else {
							prevX = e.x
						}
					} else {
						removeEdge(ci, list)
					}
				}
			} else {
				e.x += e.dx
				if e.x < prevX {
					backwardInsert(ci, list)
				} else {
					prevX = e.x
				}
			}
			ci = next
		}
		if w != 0 && rightClip-left > 0 {
			b(left, currY, rightClip-left)
		}
		currY++
		if currY >= stopY {
			break
		}
		insertNewEdges(ci, currY, list)
	}
}

func removeEdge(i int, l []edge) {
	p, n := l[i].prev, l[i].next
	l[p].next = n
	l[n].prev = p
}

func backwardInsert(i int, l []edge) {
	x := l[i].x
	p := l[i].prev
	for p != 0 && l[p].x > x {
		p = l[p].prev
	}
	if l[p].next != i {
		removeEdge(i, l)
		insertAfter(i, p, l)
	}
}

func insertAfter(i, after int, l []edge) {
	l[i].prev = after
	l[i].next = l[after].next
	l[l[after].next].prev = i
	l[after].next = i
}

func backwardInsertStart(p int, x int32, l []edge) int {
	for l[p].prev >= 0 {
		p = l[p].prev
		if l[p].x <= x {
			break
		}
	}
	return p
}

func insertNewEdges(ni int, currY int32, l []edge) {
	if l[ni].firstY != currY {
		return
	}
	pi := l[ni].prev
	if l[pi].x <= l[ni].x {
		return
	}
	start := backwardInsertStart(pi, l[ni].x, l)
	for {
		next := l[ni].next
		keep := false
		for {
			after := l[start].next
			if after == ni {
				keep = true
				break
			}
			if l[after].x >= l[ni].x {
				break
			}
			start = after
		}
		if !keep {
			removeEdge(ni, l)
			insertAfter(ni, start, l)
		}
		start = ni
		ni = next
		if l[ni].firstY != currY {
			break
		}
	}
}

// fillPathAA fills a path with anti-aliasing, non-zero winding, inside
// the clip rectangle (0, 0, width, height). It gives the coverage to b.
func fillPathAA(p *path, width, height int, b blitter) {
	bd := p.bounds()
	if bd.width() == 0 || bd.height() == 0 {
		return
	}
	l := int32(math.Floor(float64(bd.left)))
	t := int32(math.Floor(float64(bd.top)))
	r := int32(math.Ceil(float64(bd.right)))
	bt := int32(math.Ceil(float64(bd.bottom)))
	// The section with the clip.
	sl, st := max(l, 0), max(t, 0)
	sr, sb := min(r, int32(width)), min(bt, int32(height))
	if sl >= sr || st >= sb {
		return
	}
	contained := l >= 0 && t >= 0 && r <= int32(width) && bt <= int32(height)
	var clip *rect
	if !contained {
		clip = &rect{0, 0, float32(width), float32(height)}
	}
	edges := buildEdges(p, clip, aaShift)
	if edges == nil {
		return
	}
	startY, stopY := t<<aaShift, bt<<aaShift
	if !contained {
		startY = max(startY, 0)
		stopY = min(stopY, int32(height)<<aaShift)
	}
	if startY < 0 || stopY < 0 {
		return
	}
	sbl := newSuperBlitter(int(sl), int(st), int(sr-sl), b)
	fillEdges(edges, startY, stopY, int32(width)<<aaShift, func(x, y, w int32) { sbl.blitH(int(x), int(y), int(w)) })
	sbl.flush()
}

// superBlitter collects the supersampled spans of one pixel row and
// gives the row's coverage to the real blitter (scan/path_aa.rs and
// alpha_runs.rs).
type superBlitter struct {
	real      blitter
	left      int
	superLeft int
	width     int
	currIY    int
	top       int
	alpha     []uint8
	dirty     bool
}

func newSuperBlitter(left, top, width int, b blitter) *superBlitter {
	return &superBlitter{real: b, left: left, superLeft: left << aaShift, width: width, currIY: top - 1, top: top, alpha: make([]uint8, width+1)}
}

func (s *superBlitter) flush() {
	if s.currIY >= s.top && s.dirty {
		y := s.currIY
		for i := 0; i < s.width; {
			a := s.alpha[i]
			if a == 0 {
				i++
				continue
			}
			if a == 255 {
				j := i
				for j < s.width && s.alpha[j] == 255 {
					j++
				}
				s.real.blitH(s.left+i, y, j-i)
				i = j
				continue
			}
			s.real.blitAlpha(s.left+i, y, a)
			i++
		}
		clear(s.alpha)
		s.dirty = false
	}
	s.currIY = s.top - 1
}

func catchOverflow(a uint16) uint8 { return uint8(a - (a >> 8)) }

func (s *superBlitter) blitH(x, y, width int) {
	iy := y >> aaShift
	x -= s.superLeft
	if x < 0 {
		width += x
		x = 0
	}
	if iy != s.currIY {
		s.flush()
		s.currIY = iy
	}
	start, stop := x, x+width
	fb, fe := start&aaMask, stop&aaMask
	n := (stop >> aaShift) - (start >> aaShift) - 1
	if n < 0 {
		fb = fe - fb
		n = 0
		fe = 0
	} else if fb == 0 {
		n++
	} else {
		fb = aaScale - fb
	}
	maxValue := uint16((1 << (8 - aaShift)) - (((y & aaMask) + 1) >> aaShift))
	px := x >> aaShift
	if px >= s.width {
		return
	}
	s.dirty = true
	if fb != 0 {
		s.alpha[px] = catchOverflow(uint16(s.alpha[px]) + uint16(fb<<(8-2*aaShift)))
		px++
	}
	for i := 0; i < n && px < s.width; i++ {
		s.alpha[px] = catchOverflow(uint16(s.alpha[px]) + maxValue)
		px++
	}
	if fe != 0 && px < s.width {
		s.alpha[px] = s.alpha[px] + uint8(fe<<(8-2*aaShift))
	}
}
