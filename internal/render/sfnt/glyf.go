package sfnt

// OutlineBuilder takes the parts of a glyph outline, in font units with
// y up. The calls are the same as ttf-parser gives them.
type OutlineBuilder interface {
	MoveTo(x, y float32)
	LineTo(x, y float32)
	QuadTo(x1, y1, x, y float32)
	Close()
}

// Ascender gives the hhea ascender in font units.
func (f *Font) Ascender() int { return int(f.ascender) }

// Descender gives the hhea descender in font units (a negative number).
func (f *Font) Descender() int { return int(f.descender) }

func (f *Font) glyphData(g uint16) []byte {
	if int(g) >= f.numGlyphs {
		return nil
	}
	var start, end int
	if f.longLoca {
		start, end = int(u32(f.loca, 4*int(g))), int(u32(f.loca, 4*int(g)+4))
	} else {
		start, end = 2*int(u16(f.loca, 2*int(g))), 2*int(u16(f.loca, 2*int(g)+2))
	}
	if start >= end || end > len(f.glyf) {
		return nil
	}
	return f.glyf[start:end]
}

// affine is a component transform: x' = a*x + c*y + e, y' = b*x + d*y + f.
type affine struct{ a, b, c, d, e, f float32 }

var unit = affine{a: 1, d: 1}

func (t affine) apply(x, y float32) (float32, float32) {
	return t.a*x + t.c*y + t.e, t.b*x + t.d*y + t.f
}

func (t affine) isDefault() bool { return t == unit }

// concat gives t then o, as ttf-parser's Transform::combine(t, o).
func combine(t, o affine) affine {
	return affine{
		a: t.a*o.a + t.c*o.b,
		b: t.b*o.a + t.d*o.b,
		c: t.a*o.c + t.c*o.d,
		d: t.b*o.c + t.d*o.d,
		e: t.a*o.e + t.c*o.f + t.e,
		f: t.b*o.e + t.d*o.f + t.f,
	}
}

// Outline gives the outline of a glyph to b, as ttf-parser does. It
// reports false if the glyph has no outline.
func (f *Font) Outline(g uint16, b OutlineBuilder) bool {
	ob := &outliner{b: b}
	f.outline(g, unit, ob, 0)
	return ob.any
}

type outliner struct {
	b   OutlineBuilder
	t   affine
	any bool

	firstOn, firstOff, lastOff       [2]float32
	hasFirstOn, hasFirstOff, hasLast bool
}

func (o *outliner) moveTo(x, y float32) {
	if !o.t.isDefault() {
		x, y = o.t.apply(x, y)
	}
	o.any = true
	o.b.MoveTo(x, y)
}

func (o *outliner) lineTo(x, y float32) {
	if !o.t.isDefault() {
		x, y = o.t.apply(x, y)
	}
	o.b.LineTo(x, y)
}

func (o *outliner) quadTo(x1, y1, x, y float32) {
	if !o.t.isDefault() {
		x1, y1 = o.t.apply(x1, y1)
		x, y = o.t.apply(x, y)
	}
	o.b.QuadTo(x1, y1, x, y)
}

func lerp(a, b [2]float32) [2]float32 {
	return [2]float32{a[0] + 0.5*(b[0]-a[0]), a[1] + 0.5*(b[1]-a[1])}
}

func (o *outliner) push(p [2]float32, on, last bool) {
	if !o.hasFirstOn {
		if on {
			o.firstOn, o.hasFirstOn = p, true
			o.moveTo(p[0], p[1])
		} else if o.hasFirstOff {
			mid := lerp(o.firstOff, p)
			o.firstOn, o.hasFirstOn = mid, true
			o.lastOff, o.hasLast = p, true
			o.moveTo(mid[0], mid[1])
		} else {
			o.firstOff, o.hasFirstOff = p, true
		}
	} else {
		switch {
		case o.hasLast && on:
			o.hasLast = false
			o.quadTo(o.lastOff[0], o.lastOff[1], p[0], p[1])
		case o.hasLast && !on:
			mid := lerp(o.lastOff, p)
			o.quadTo(o.lastOff[0], o.lastOff[1], mid[0], mid[1])
			o.lastOff = p
		case on:
			o.lineTo(p[0], p[1])
		default:
			o.lastOff, o.hasLast = p, true
		}
	}
	if last {
		o.finish()
	}
}

func (o *outliner) finish() {
	if o.hasFirstOff && o.hasLast {
		mid := lerp(o.lastOff, o.firstOff)
		o.quadTo(o.lastOff[0], o.lastOff[1], mid[0], mid[1])
		o.hasLast = false
	}
	switch {
	case o.hasFirstOn && o.hasFirstOff:
		o.quadTo(o.firstOff[0], o.firstOff[1], o.firstOn[0], o.firstOn[1])
	case o.hasFirstOn && o.hasLast:
		o.quadTo(o.lastOff[0], o.lastOff[1], o.firstOn[0], o.firstOn[1])
	case o.hasFirstOn:
		o.lineTo(o.firstOn[0], o.firstOn[1])
	}
	o.hasFirstOn, o.hasFirstOff, o.hasLast = false, false, false
	if o.any {
		o.b.Close()
	}
}

func (f *Font) outline(g uint16, t affine, o *outliner, depth int) {
	d := f.glyphData(g)
	if len(d) < 10 || depth > 32 {
		return
	}
	n := int(i16(d, 0))
	if n >= 0 {
		o.t = t
		f.simple(d, n, o)
		return
	}
	f.composite(d, t, o, depth)
}

func (f *Font) simple(d []byte, contours int, o *outliner) {
	ends := make([]int, contours)
	for i := range ends {
		ends[i] = int(u16(d, 10+2*i))
	}
	if contours == 0 {
		return
	}
	np := ends[contours-1] + 1
	p := 10 + 2*contours
	p += 2 + int(u16(d, p)) // instructions
	flags := make([]byte, 0, np)
	for len(flags) < np && p < len(d) {
		fl := d[p]
		p++
		flags = append(flags, fl)
		if fl&8 != 0 && p < len(d) {
			r := int(d[p])
			p++
			for k := 0; k < r && len(flags) < np; k++ {
				flags = append(flags, fl)
			}
		}
	}
	if len(flags) < np {
		return
	}
	xs := make([]int16, np)
	var x int16
	for i, fl := range flags {
		switch {
		case fl&2 != 0:
			if p >= len(d) {
				return
			}
			v := int16(d[p])
			p++
			if fl&16 == 0 {
				v = -v
			}
			x += v
		case fl&16 == 0:
			x += i16(d, p)
			p += 2
		}
		xs[i] = x
	}
	ys := make([]int16, np)
	var y int16
	for i, fl := range flags {
		switch {
		case fl&4 != 0:
			if p >= len(d) {
				return
			}
			v := int16(d[p])
			p++
			if fl&32 == 0 {
				v = -v
			}
			y += v
		case fl&32 == 0:
			y += i16(d, p)
			p += 2
		}
		ys[i] = y
	}
	c := 0
	for i := 0; i < np; i++ {
		last := i == ends[c]
		o.push([2]float32{float32(xs[i]), float32(ys[i])}, flags[i]&1 != 0, last)
		if last {
			c++
		}
	}
}

func (f *Font) composite(d []byte, t affine, o *outliner, depth int) {
	p := 10
	for {
		if p+4 > len(d) {
			return
		}
		flags := u16(d, p)
		g := u16(d, p+2)
		p += 4
		var dx, dy float32
		if flags&1 != 0 {
			dx, dy = float32(i16(d, p)), float32(i16(d, p+2))
			p += 4
		} else {
			dx, dy = float32(int8(d[p])), float32(int8(d[p+1]))
			p += 2
		}
		ts := affine{a: 1, d: 1, e: dx, f: dy}
		f2 := func(o int) float32 { return float32(i16(d, o)) / 16384 }
		switch {
		case flags&0x8 != 0:
			ts.a = f2(p)
			ts.d = ts.a
			p += 2
		case flags&0x40 != 0:
			ts.a, ts.d = f2(p), f2(p+2)
			p += 4
		case flags&0x80 != 0:
			ts.a, ts.b, ts.c, ts.d = f2(p), f2(p+2), f2(p+4), f2(p+6)
			p += 8
		}
		// Only "args are x and y values" is supported, as tally's fonts use.
		if flags&2 != 0 {
			f.outline(g, combine(t, ts), o, depth+1)
		}
		if flags&0x20 == 0 {
			return
		}
	}
}
