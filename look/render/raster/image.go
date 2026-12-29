package raster

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	stdcolor "image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

// Images: data URIs with PNG, JPEG or SVG, as resvg 0.34 draws them.

func (c *converter) image(e *element) ([]node, error) {
	href, ok := e.attrs["href"]
	if !ok {
		return nil, errors.New("raster: <image> without href")
	}
	x, err := e.num("x", 0)
	if err != nil {
		return nil, err
	}
	y, err := e.num("y", 0)
	if err != nil {
		return nil, err
	}
	w, err := e.num("width", 0)
	if err != nil {
		return nil, err
	}
	h, err := e.num("height", 0)
	if err != nil {
		return nil, err
	}
	if !(w > 0) || !(h > 0) {
		return nil, nil
	}
	n := &imageNode{view: rect{x, y, x + w, y + h}}
	switch par := strings.TrimSpace(e.attrs["preserveAspectRatio"]); par {
	case "", "xMidYMid", "xMidYMid meet":
	case "xMidYMid slice":
		n.slice = true
	default:
		return nil, fmt.Errorf("raster: unsupported preserveAspectRatio %q", par)
	}
	mime, data, err := dataURI(href)
	if err != nil {
		return nil, err
	}
	switch mime {
	case "image/png":
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("raster: %w", err)
		}
		n.raster = premultiplied(img)
	case "image/jpeg", "image/jpg":
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("raster: %w", err)
		}
		n.raster = premultiplied(img)
	case "image/svg+xml":
		t, err := c.subTree(string(data))
		if err != nil {
			return nil, err
		}
		n.vector = t
	default:
		return nil, fmt.Errorf("raster: unsupported image type %q", mime)
	}
	return []node{n}, nil
}

func (c *converter) subTree(src string) (*tree, error) {
	r := &Rasterizer{fonts: c.fonts}
	return r.parseTree(src)
}

func dataURI(s string) (string, []byte, error) {
	rest, ok := strings.CutPrefix(s, "data:")
	if !ok {
		return "", nil, errors.New("raster: only data URIs are supported in <image>")
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return "", nil, errors.New("raster: bad data URI")
	}
	mime, enc, _ := strings.Cut(meta, ";")
	if enc != "base64" {
		return "", nil, errors.New("raster: only base64 data URIs are supported")
	}
	data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(payload), ""))
	if err != nil {
		return "", nil, fmt.Errorf("raster: %w", err)
	}
	return mime, data, nil
}

func premultiplyU8(c, a uint8) uint8 {
	prod := uint32(c)*uint32(a) + 128
	return uint8((prod + (prod >> 8)) >> 8)
}

// premultiplied converts a decoded image as tiny-skia does: straight
// RGBA8, then premultiplied.
func premultiplied(img image.Image) *pixmap {
	b := img.Bounds()
	p := newPixmap(b.Dx(), b.Dy())
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := stdcolor.NRGBAModel.Convert(img.At(x, y)).(stdcolor.NRGBA)
			p.pix[i] = premultiplyU8(c.R, c.A)
			p.pix[i+1] = premultiplyU8(c.G, c.A)
			p.pix[i+2] = premultiplyU8(c.B, c.A)
			p.pix[i+3] = c.A
			i += 4
		}
	}
	return p
}

// fitViewBox is resvg's fit_view_box for xMidYMid, in float32.
func fitViewBox(w, h float32, view rect, slice bool) (float32, float32) {
	vw, vh := view.width(), view.height()
	rw := vh * w / h
	withH := rw >= vw
	if slice {
		withH = rw <= vw
	}
	if !withH {
		return rw, vh
	}
	return vw, vw * h / w
}

// pattern is tiny-skia's Pattern shader with Pad and Bicubic, in the
// highp pipeline.
type pattern struct {
	src *pixmap
	inv transform // device to image pixels
}

func (p *pattern) lowp() bool              { return false }
func (p *pattern) opaque() bool            { return false }
func (p *pattern) at16(x, y int) [4]uint32 { panic("raster: pattern is highp") }

func fract(v float32) float32 { return v - float32(math.Floor(float64(v))) }

func bicubicNear(t float32) float32 {
	return mul(t, mul(t, mul(-21.0/18.0, t)+27.0/18.0)+9.0/18.0) + 1.0/18.0
}

func bicubicFar(t float32) float32 {
	return mul(mul(t, t), mul(7.0/18.0, t)-6.0/18.0)
}

func ulpSub(v float32) float32 { return math.Float32frombits(math.Float32bits(v) - 1) }

func (p *pattern) atF(px, py int) [4]float32 {
	x0 := float32(px) + 0.5
	y0 := float32(py) + 0.5
	t := p.inv
	x := mul(x0, t.sx) + (mul(y0, t.kx) + t.tx)
	y := mul(x0, t.ky) + (mul(y0, t.sy) + t.ty)
	fx := fract(x + 0.5)
	fy := fract(y + 0.5)
	wx := [4]float32{bicubicFar(1 - fx), bicubicNear(1 - fx), bicubicNear(fx), bicubicFar(fx)}
	wy := [4]float32{bicubicFar(1 - fy), bicubicNear(1 - fy), bicubicNear(fy), bicubicFar(fy)}
	w, h := ulpSub(float32(p.src.w)), ulpSub(float32(p.src.h))
	var out [4]float32
	sy := y - 1.5
	for j := 0; j < 4; j++ {
		sx := x - 1.5
		for i := 0; i < 4; i++ {
			cx := max(0, min(w, sx))
			cy := max(0, min(h, sy))
			o := 4 * (int(cy)*p.src.w + int(cx))
			wt := mul(wx[i], wy[j])
			for k := range 4 {
				v := float32(p.src.pix[o+k]) * (1.0 / 255)
				out[k] = mul(wt, v) + out[k]
			}
			sx += 1
		}
		sy += 1
	}
	for k := range 4 {
		out[k] = min(1, max(0, out[k]))
	}
	return out
}

// gradientShader is tiny-skia's linear gradient with Pad, in the lowp
// pipeline.
type gradientShader struct {
	inv            transform // device to gradient space
	x1, y1, dx, dy float32
	ts             []float32 // t values of the stops
	cs             [][4]float32
	opq            bool
}

func newGradientShader(g *linearGradient, total transform, op uint8) (*gradientShader, bool) {
	inv, ok := total.invert()
	if !ok {
		return nil, false
	}
	s := &gradientShader{inv: inv, x1: g.x1, y1: g.y1, dx: g.x2 - g.x1, dy: g.y2 - g.y1, opq: true}
	o := float32(op) / 255
	for _, st := range g.stops {
		a := st.a * o
		s.ts = append(s.ts, st.offset)
		s.cs = append(s.cs, [4]float32{float32(st.c.r) / 255, float32(st.c.g) / 255, float32(st.c.b) / 255, a})
		if a != 1 {
			s.opq = false
		}
	}
	return s, true
}

func (g *gradientShader) lowp() bool   { return true }
func (g *gradientShader) opaque() bool { return g.opq }
func (g *gradientShader) atF(x, y int) [4]float32 {
	panic("raster: gradient is lowp")
}

func (g *gradientShader) at16(px, py int) [4]uint32 {
	x0 := float32(px) + 0.5
	y0 := float32(py) + 0.5
	t := g.inv
	x := mul(x0, t.sx) + (mul(y0, t.kx) + t.tx)
	y := mul(x0, t.ky) + (mul(y0, t.sy) + t.ty)
	l2 := g.dx*g.dx + g.dy*g.dy
	u := ((x-g.x1)*g.dx + (y-g.y1)*g.dy) / l2
	var c [4]float32
	switch {
	case u <= g.ts[0]:
		c = g.cs[0]
	case u >= g.ts[len(g.ts)-1]:
		c = g.cs[len(g.cs)-1]
	default:
		for i := 1; i < len(g.ts); i++ {
			if u < g.ts[i] {
				t0, t1 := g.ts[i-1], g.ts[i]
				f := (u - t0) / (t1 - t0)
				for k := range 4 {
					c[k] = g.cs[i-1][k] + (g.cs[i][k]-g.cs[i-1][k])*f
				}
				break
			}
		}
	}
	if !g.opq {
		for k := range 3 {
			c[k] *= c[3]
		}
	}
	var out [4]uint32
	for k := range 4 {
		out[k] = uint32(max(0, min(1, c[k]))*255 + 0.5)
	}
	return out
}
