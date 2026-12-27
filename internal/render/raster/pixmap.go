package raster

import "math"

// The pixel side: premultiplied RGBA pixmaps, masks and the paint
// pipeline. The arithmetic is tiny-skia's: the "lowp" pipeline (16-bit
// integers) for solid colours and gradients, the "highp" pipeline
// (float32) for images.

type pixmap struct {
	w, h int
	pix  []uint8 // premultiplied RGBA
}

func newPixmap(w, h int) *pixmap { return &pixmap{w: w, h: h, pix: make([]uint8, 4*w*h)} }

// mask is an 8-bit coverage mask the size of a pixmap.
type mask struct {
	w, h int
	a    []uint8
}

func div255(v uint32) uint32 { return (v + 255) >> 8 }

func fromFloat(f float32) uint32 { return uint32(f*255 + 0.5) }

// shader gives the source colour of a pixel.
type shader interface {
	// lowp reports if the shader runs in the 16-bit pipeline.
	lowp() bool
	// opaque reports if every pixel has alpha 1.
	opaque() bool
	// at16 gives the lowp colour of pixel (x, y): premultiplied, 0..255.
	at16(x, y int) [4]uint32
	// atF gives the highp colour of pixel (x, y): premultiplied, 0..1.
	atF(x, y int) [4]float32
}

// solid is a uniform colour.
type solid struct {
	c [4]uint32 // lowp, premultiplied
}

func newSolid(r, g, b, a uint8) solid {
	// Color::from_rgba8, premultiply, then push_uniform_color.
	fa := float32(a) / 255
	ch := func(v uint8) uint32 { return fromFloat(mul(float32(v)/255, fa)) }
	return solid{c: [4]uint32{ch(r), ch(g), ch(b), fromFloat(fa)}}
}

func (s solid) lowp() bool              { return true }
func (s solid) opaque() bool            { return s.c[3] == 255 }
func (s solid) at16(x, y int) [4]uint32 { return s.c }
func (s solid) atF(x, y int) [4]float32 { panic("raster: solid is lowp") }

// blend is the blend mode of a paint.
type blend uint8

const (
	sourceOver blend = iota
	clearMode
)

// painter is tiny-skia's RasterPipelineBlitter for one paint.
type painter struct {
	dst   *pixmap
	src   shader
	mask  *mask
	blend blend
}

func (p *painter) blitH(x, y, w int) {
	for i := x; i < x+w; i++ {
		p.pixel(i, y, 255, true)
	}
}

func (p *painter) blitAlpha(x, y int, a uint8) { p.pixel(x, y, a, false) }

// pixel paints one pixel with the coverage a. full is true for the
// "rect" pipeline that tiny-skia uses for spans of full coverage.
func (p *painter) pixel(x, y int, a uint8, full bool) {
	o := 4 * (y*p.dst.w + x)
	d := p.dst.pix[o : o+4 : o+4]
	if p.blend == clearMode {
		if full {
			d[0], d[1], d[2], d[3] = 0, 0, 0, 0
			return
		}
		c := fromFloat(float32(a) * (1.0 / 255))
		for i := range 4 {
			d[i] = uint8(div255(uint32(d[i]) * (255 - c)))
		}
		return
	}
	var m uint32 = 255
	if p.mask != nil {
		m = uint32(p.mask.a[y*p.mask.w+x])
		if m == 0 {
			return
		}
	}
	if p.src.lowp() {
		s := p.src.at16(x, y)
		if p.mask == nil && p.src.opaque() {
			// tiny-skia turns source-over into the Source mode here.
			if full {
				d[0], d[1], d[2], d[3] = uint8(s[0]), uint8(s[1]), uint8(s[2]), uint8(s[3])
				return
			}
			c := fromFloat(float32(a) * (1.0 / 255))
			for i := range 4 {
				d[i] = uint8(div255(uint32(d[i])*(255-c) + s[i]*c))
			}
			return
		}
		if p.mask != nil {
			for i := range 4 {
				s[i] = div255(s[i] * m)
			}
		}
		if !full {
			c := fromFloat(float32(a) * (1.0 / 255))
			for i := range 4 {
				s[i] = div255(s[i] * c)
			}
		}
		ia := 255 - s[3]
		for i := range 4 {
			d[i] = uint8(s[i] + div255(uint32(d[i])*ia))
		}
		return
	}
	s := p.src.atF(x, y)
	if p.mask != nil {
		c := float32(m) / 255
		for i := range 4 {
			s[i] = mul(s[i], c)
		}
	}
	if !full {
		c := float32(a) * (1.0 / 255)
		for i := range 4 {
			s[i] = mul(s[i], c)
		}
	}
	ia := 1 - s[3]
	for i := range 4 {
		dv := float32(d[i]) * (1.0 / 255)
		d[i] = unnorm(mul(dv, ia) + s[i])
	}
}

func unnorm(v float32) uint8 {
	v = max(0, min(1, v))
	return uint8(math.RoundToEven(float64(mul(v, 255))))
}

// maskBlitter fills a mask with coverage (tiny-skia's new_mask blitter).
type maskBlitter struct{ m *mask }

func (b maskBlitter) blitH(x, y, w int) {
	row := b.m.a[y*b.m.w:]
	for i := x; i < x+w; i++ {
		row[i] = 255
	}
}

func (b maskBlitter) blitAlpha(x, y int, a uint8) {
	o := y*b.m.w + x
	c := fromFloat(float32(a) * (1.0 / 255))
	d := uint32(b.m.a[o])
	b.m.a[o] = uint8(div255(d*(255-c) + 255*c))
}

// fillPath fills a path with a paint, as tiny-skia's fill_path with
// anti-aliasing and the non-zero rule. The path is in device space.
func (p *painter) fillPath(pt *path) {
	fillPathAA(pt, p.dst.w, p.dst.h, p)
}

// rectMask is resvg's create_rect_mask: the coverage of a rectangle.
func rectMask(w, h int, r rect, t transform) *mask {
	m := &mask{w: w, h: h, a: make([]uint8, w*h)}
	pt := rectPath(r.left, r.top, r.width(), r.height()).transform(t)
	fillPathAA(pt, w, h, maskBlitter{m})
	return m
}

// drawPixmap draws src at the integer offset (x, y) with source-over,
// as tiny-skia's draw_pixmap with an identity transform: a lowp pattern
// with Nearest sampling.
func (dst *pixmap) drawPixmap(src *pixmap, x, y int, m *mask) {
	for sy := 0; sy < src.h; sy++ {
		dy := sy + y
		if dy < 0 || dy >= dst.h {
			continue
		}
		for sx := 0; sx < src.w; sx++ {
			dx := sx + x
			if dx < 0 || dx >= dst.w {
				continue
			}
			so := 4 * (sy*src.w + sx)
			s := [4]uint32{uint32(src.pix[so]), uint32(src.pix[so+1]), uint32(src.pix[so+2]), uint32(src.pix[so+3])}
			if m != nil {
				c := uint32(m.a[dy*m.w+dx])
				if c == 0 {
					continue
				}
				for i := range 4 {
					s[i] = div255(s[i] * c)
				}
			}
			do := 4 * (dy*dst.w + dx)
			ia := 255 - s[3]
			for i := range 4 {
				dst.pix[do+i] = uint8(s[i] + div255(uint32(dst.pix[do+i])*ia))
			}
		}
	}
}

// applyMask is tiny-skia's apply_mask: destination-in with the mask.
func (dst *pixmap) applyMask(m *mask) {
	for i, c := range m.a {
		for k := range 4 {
			dst.pix[4*i+k] = uint8(div255(uint32(dst.pix[4*i+k]) * uint32(c)))
		}
	}
}
