package raster

import (
	"errors"
	"math"
	"strconv"
)

// Path data, as usvg reads it: svgtypes' SimplifyingPathParser (in
// float64), arcs to cubics with kurbo (tolerance 0.1), then tiny-skia
// points in float32. Both are under the MIT or Apache 2.0 licence.

type pathParser struct {
	s string
	i int
}

func (p *pathParser) skipSpaces() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *pathParser) skipSpacesComma() {
	p.skipSpaces()
	if p.i < len(p.s) && p.s[p.i] == ',' {
		p.i++
		p.skipSpaces()
	}
}

func (p *pathParser) number() (float64, error) {
	p.skipSpaces()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := false
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		digits = true
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			digits = true
		}
	}
	if !digits {
		return 0, errors.New("raster: bad number in path data")
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		j := p.i + 1
		if j < len(p.s) && (p.s[j] == '+' || p.s[j] == '-') {
			j++
		}
		if j < len(p.s) && p.s[j] >= '0' && p.s[j] <= '9' {
			p.i = j
			for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
				p.i++
			}
		}
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	p.skipSpacesComma()
	return v, err
}

func (p *pathParser) flag() (bool, error) {
	p.skipSpaces()
	if p.i >= len(p.s) {
		return false, errors.New("raster: bad flag in path data")
	}
	c := p.s[p.i]
	p.i++
	p.skipSpacesComma()
	switch c {
	case '0':
		return false, nil
	case '1':
		return true, nil
	}
	return false, errors.New("raster: bad flag in path data")
}

func isCommand(c byte) bool {
	switch c | 0x20 {
	case 'm', 'l', 'h', 'v', 'c', 's', 'q', 't', 'a', 'z':
		return true
	}
	return false
}

func isNumberStart(c byte) bool {
	return (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+'
}

// parsePathData converts SVG path data to a path. Like usvg, it keeps
// the segments before the first error.
func parsePathData(d string) *path {
	b := newPathBuilder()
	p := &pathParser{s: d}
	var prevCmd byte
	var prevX, prevY, prevMX, prevMY float64
	var prevTX, prevTY float64
	// The control point of the last segment, for S and T.
	var lastC2X, lastC2Y, lastQX, lastQY float64
	var lastKind byte // 'C', 'Q', 'T' or 0
	prevClose := false
	first := true
	for {
		p.skipSpaces()
		if p.i >= len(p.s) {
			break
		}
		c := p.s[p.i]
		var cmd byte
		if isCommand(c) {
			cmd = c
			p.i++
		} else if isNumberStart(c) && prevCmd != 0 && prevCmd|0x20 != 'z' {
			cmd = prevCmd
			switch cmd {
			case 'M':
				cmd = 'L'
			case 'm':
				cmd = 'l'
			}
		} else {
			break
		}
		if first && cmd|0x20 != 'm' {
			break
		}
		first = false
		abs := cmd < 'a'
		lc := cmd | 0x20
		if prevClose && lc != 'm' && lc != 'z' {
			b.moveTo(float32(prevMX), float32(prevMY))
		}
		var err error
		num := func() float64 {
			if err != nil {
				return 0
			}
			var v float64
			v, err = p.number()
			return v
		}
		kind := byte(0)
		switch lc {
		case 'm':
			x, y := num(), num()
			if err != nil {
				return b.finish()
			}
			if !abs {
				if prevClose {
					x += prevMX
					y += prevMY
				} else {
					x += prevX
					y += prevY
				}
			}
			b.moveTo(float32(x), float32(y))
			prevX, prevY, prevMX, prevMY = x, y, x, y
			prevClose = false
		case 'l', 'h', 'v':
			x, y := prevX, prevY
			switch lc {
			case 'l':
				x, y = num(), num()
				if !abs {
					x += prevX
					y += prevY
				}
			case 'h':
				x = num()
				if !abs {
					x += prevX
				}
			case 'v':
				y = num()
				if !abs {
					y += prevY
				}
			}
			if err != nil {
				return b.finish()
			}
			b.lineTo(float32(x), float32(y))
			prevX, prevY = x, y
			prevClose = false
		case 'c', 's':
			var x1, y1 float64
			if lc == 'c' {
				x1, y1 = num(), num()
				if !abs {
					x1 += prevX
					y1 += prevY
				}
			} else if lastKind == 'C' {
				x1, y1 = prevX*2-lastC2X, prevY*2-lastC2Y
			} else {
				x1, y1 = prevX, prevY
			}
			x2, y2, x, y := num(), num(), num(), num()
			if err != nil {
				return b.finish()
			}
			if !abs {
				x2 += prevX
				y2 += prevY
				x += prevX
				y += prevY
			}
			b.cubicTo(float32(x1), float32(y1), float32(x2), float32(y2), float32(x), float32(y))
			lastC2X, lastC2Y = x2, y2
			kind = 'C'
			prevX, prevY = x, y
			prevClose = false
		case 'q':
			x1, y1, x, y := num(), num(), num(), num()
			if err != nil {
				return b.finish()
			}
			if !abs {
				x1 += prevX
				y1 += prevY
				x += prevX
				y += prevY
			}
			b.quadTo(float32(x1), float32(y1), float32(x), float32(y))
			lastQX, lastQY = x1, y1
			kind = 'Q'
			prevX, prevY = x, y
			prevClose = false
		case 't':
			var x1, y1 float64
			switch lastKind {
			case 'Q':
				x1, y1 = prevX*2-lastQX, prevY*2-lastQY
			case 'T':
				x1, y1 = prevX*2-prevTX, prevY*2-prevTY
			default:
				x1, y1 = prevX, prevY
			}
			prevTX, prevTY = x1, y1
			x, y := num(), num()
			if err != nil {
				return b.finish()
			}
			if !abs {
				x += prevX
				y += prevY
			}
			b.quadTo(float32(x1), float32(y1), float32(x), float32(y))
			kind = 'T'
			prevX, prevY = x, y
			prevClose = false
		case 'a':
			rx, ry, rot := num(), num(), num()
			var large, sweep bool
			if err == nil {
				large, err = p.flag()
			}
			if err == nil {
				sweep, err = p.flag()
			}
			x, y := num(), num()
			if err != nil {
				return b.finish()
			}
			if !abs {
				x += prevX
				y += prevY
			}
			arcTo(b, prevX, prevY, rx, ry, rot, large, sweep, x, y)
			prevX, prevY = x, y
			prevClose = false
		case 'z':
			if !prevClose {
				b.close()
			}
			prevX, prevY = prevMX, prevMY
			prevClose = true
		}
		lastKind = kind
		prevCmd = cmd
	}
	return b.finish()
}

// arcTo adds an SVG arc as cubics, as kurbo's Arc::from_svg_arc and
// to_cubic_beziers(0.1) give them, or a line if the arc is straight.
func arcTo(b *pathBuilder, fx, fy, rx, ry, rotDeg float64, large, sweep bool, tx, ty float64) {
	if math.Abs(rx) <= 1e-5 || math.Abs(ry) <= 1e-5 || (fx == tx && fy == ty) {
		b.lineTo(float32(tx), float32(ty))
		return
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	xr := math.Mod(rotDeg*(math.Pi/180), 2*math.Pi)
	sinPhi, cosPhi := math.Sincos(xr)
	hdx, hdy := (fx-tx)*0.5, (fy-ty)*0.5
	hsx, hsy := (fx+tx)*0.5, (fy+ty)*0.5
	px := cosPhi*hdx + sinPhi*hdy
	py := -sinPhi*hdx + cosPhi*hdy
	rf := px*px/(rx*rx) + py*py/(ry*ry)
	if rf > 1 {
		s := math.Sqrt(rf)
		rx *= s
		ry *= s
	}
	rxry := rx * ry
	rxpy := rx * py
	rypx := ry * px
	sum := rxpy*rxpy + rypx*rypx
	sign := 1.0
	if large == sweep {
		sign = -1
	}
	coe := sign * math.Sqrt(math.Abs((rxry*rxry-sum)/sum))
	tcx := coe * rxpy / ry
	tcy := -coe * rypx / rx
	cx := cosPhi*tcx - sinPhi*tcy + hsx
	cy := sinPhi*tcx + cosPhi*tcy + hsy
	start := math.Atan2((py-tcy)/ry, (px-tcx)/rx)
	sweepA := math.Mod(math.Atan2((-py-tcy)/ry, (-px-tcx)/rx)-start, 2*math.Pi)
	if sweep && sweepA < 0 {
		sweepA += 2 * math.Pi
	} else if !sweep && sweepA > 0 {
		sweepA -= 2 * math.Pi
	}
	// Arc::append_iter.
	sign = 0
	if sweepA > 0 {
		sign = 1
	} else if sweepA < 0 {
		sign = -1
	}
	scaledErr := max(rx, ry) / 0.1
	nErr := max(math.Pow(1.1163*scaledErr, 1.0/6), 3.999_999)
	n := math.Ceil(nErr * math.Abs(sweepA) * (1 / (2 * math.Pi)))
	step := sweepA / n
	arm := (4.0 / 3.0) * math.Abs(math.Tan(0.25*step)) * sign
	sample := func(angle float64) (float64, float64) {
		s, c := math.Sincos(angle)
		u, v := rx*c, ry*s
		rs, rc := math.Sincos(xr)
		return u*rc - v*rs, u*rs + v*rc
	}
	a0 := start
	p0x, p0y := sample(a0)
	for i := 0; i < int(n); i++ {
		a1 := a0 + step
		tx0, ty0 := sample(a0 + math.Pi/2)
		p1x, p1y := p0x+arm*tx0, p0y+arm*ty0
		p3x, p3y := sample(a1)
		tx1, ty1 := sample(a1 + math.Pi/2)
		p2x, p2y := p3x-arm*tx1, p3y-arm*ty1
		b.cubicTo(float32(cx+p1x), float32(cy+p1y), float32(cx+p2x), float32(cy+p2y), float32(cx+p3x), float32(cy+p3y))
		a0 = a1
		p0x, p0y = p3x, p3y
	}
}
