// Package raster draws the SVG that package render writes, in pure Go
// with the standard library only, and the embedded fonts. It is a port of
// the parts of resvg 0.34 (usvg, tiny-skia 0.10) that the TypeScript
// tally used through resvg-js, so the pixels are the same or very near:
// the same scan converter and pixel arithmetic, the same text layout,
// the same layers and clips. It reads only the SVG subset that package
// render writes; other SVG gives an error. The gate is the pixels in
// testdata/golden/png.
package raster

import (
	"image"
	"math"
)

// Rasterizer draws SVG. It is safe for use by many goroutines.
type Rasterizer struct {
	fonts *fontSet
}

// New parses the embedded fonts.
func New() (*Rasterizer, error) {
	fs, err := newFontSet()
	if err != nil {
		return nil, err
	}
	return &Rasterizer{fonts: fs}, nil
}

// Rasterize gives straight RGBA pixels of an SVG at a scale. The image
// is the SVG size times the scale, rounded, as resvg-js's zoom gives it.
func (r *Rasterizer) Rasterize(svg string, scale float64) (*image.NRGBA, error) {
	t, err := r.parseTree(svg)
	if err != nil {
		return nil, err
	}
	z := float32(scale)
	w := max(1, int(math.Round(float64(roundSize(t.w)*z))))
	h := max(1, int(math.Round(float64(roundSize(t.h)*z))))
	pm := newPixmap(w, h)
	// resvg-js scales the tree to the rounded pixel size on each axis.
	t.render(transform{sx: float32(w) / t.w, sy: float32(h) / t.h}, pm)
	return pm.demultiply(), nil
}

func roundSize(v float32) float32 { return float32(max(1, math.Round(float64(v)))) }

// demultiply gives straight RGBA, as tiny-skia's PNG encoder does.
func (p *pixmap) demultiply() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, p.w, p.h))
	for i := 0; i < len(p.pix); i += 4 {
		a := p.pix[i+3]
		switch a {
		case 255:
			copy(img.Pix[i:i+4], p.pix[i:i+4])
		case 0:
		default:
			fa := float32(a) / 255
			for k := range 3 {
				img.Pix[i+k] = uint8(float32(p.pix[i+k])/fa + 0.5)
			}
			img.Pix[i+3] = a
		}
	}
	return img
}

type intRect struct{ x, y, w, h int }

type renderCtx struct {
	maxBBox intRect
}

func (t *tree) render(ts transform, pm *pixmap) {
	ctx := renderCtx{maxBBox: intRect{-2 * pm.w, -2 * pm.h, 4 * pm.w, 4 * pm.h}}
	ctx.nodes(t.children, ts.preConcat(t.viewTs), pm)
}

func (c *renderCtx) nodes(ns []node, ts transform, pm *pixmap) {
	for _, n := range ns {
		switch n := n.(type) {
		case *group:
			c.group(n, ts, pm)
		case *fillNode:
			fillWith(n.p, n.paint, n.bbox, ts, pm, sourceOver)
		case *strokeNode:
			s := resolutionScale(ts)
			if o := strokePath(n.p, n.style, float64(s)); o != nil {
				fillWith(o, n.paint, n.p.bounds(), ts, pm, sourceOver)
			}
		case *imageNode:
			c.image(n, ts, pm)
		}
	}
}

func resolutionScale(ts transform) float32 {
	sx := float32(math.Hypot(float64(ts.sx), float64(ts.kx)))
	sy := float32(math.Hypot(float64(ts.ky), float64(ts.sy)))
	if s := max(sx, sy); s > 0 && !math.IsInf(float64(s), 0) {
		return s
	}
	return 1
}

// fillWith fills a path in user space with a paint.
func fillWith(p *path, pt paint, bbox rect, ts transform, pm *pixmap, mode blend) {
	var sh shader
	if pt.gradient != nil {
		g := pt.gradient
		gts := identity
		if !g.userSpace {
			gts = transform{sx: bbox.width(), sy: bbox.height(), tx: bbox.left, ty: bbox.top}
		}
		gs, ok := newGradientShader(g, ts.preConcat(gts), pt.opacity)
		if !ok {
			return
		}
		sh = gs
	} else {
		sh = newSolid(pt.c.r, pt.c.g, pt.c.b, pt.opacity)
	}
	pa := &painter{dst: pm, src: sh, blend: mode}
	pa.fillPath(p.transform(ts))
}

func (c *renderCtx) group(g *group, ts transform, pm *pixmap) {
	ts = ts.preConcat(g.ts)
	if g.clip == nil {
		c.nodes(g.children, ts, pm)
		return
	}
	if !g.hasBBox {
		return
	}
	bb := g.bbox.transform(ts)
	ib := intRect{
		x: int(floor32(bb.left)) - 2,
		y: int(floor32(bb.top)) - 2,
		w: int(ceil32(bb.width())) + 4,
		h: int(ceil32(bb.height())) + 4,
	}
	ib = fitToRect(ib, c.maxBBox)
	if ib.w <= 0 || ib.h <= 0 {
		return
	}
	dx := bb.left - (bb.left - float32(ib.x))
	dy := bb.top - (bb.top - float32(ib.y))
	lts := translate(-dx, -dy).preConcat(ts)
	sub := newPixmap(ib.w, ib.h)
	c.nodes(g.children, lts, sub)
	// The clip (resvg's clip.rs).
	cp := newPixmap(ib.w, ib.h)
	for i := 3; i < len(cp.pix); i += 4 {
		cp.pix[i] = 255
	}
	for _, f := range g.clip {
		fillWith(f.p, paint{opacity: 255}, f.bbox, lts, cp, clearMode)
	}
	m := &mask{w: ib.w, h: ib.h, a: make([]uint8, ib.w*ib.h)}
	for i := range m.a {
		m.a[i] = 255 - cp.pix[4*i+3]
	}
	sub.applyMask(m)
	pm.drawPixmap(sub, ib.x, ib.y, nil)
}

func floor32(v float32) float32 { return float32(math.Floor(float64(v))) }
func ceil32(v float32) float32  { return float32(math.Ceil(float64(v))) }

func fitToRect(r, b intRect) intRect {
	l, t := max(r.x, b.x), max(r.y, b.y)
	rr, bb := min(r.x+r.w, b.x+b.w), min(r.y+r.h, b.y+b.h)
	return intRect{l, t, rr - l, bb - t}
}

func (c *renderCtx) image(n *imageNode, ts transform, pm *pixmap) {
	if n.raster != nil {
		iw, ih := float32(n.raster.w), float32(n.raster.h)
		nw, nh := fitViewBox(iw, ih, n.view, n.slice)
		x := n.view.left + (n.view.width()-nw)/2
		y := n.view.top + (n.view.height()-nh)/2
		pts := transform{sx: nw / iw, sy: nh / ih, tx: x, ty: y}
		var m *mask
		if n.slice {
			m = rectMask(pm.w, pm.h, n.view, ts)
		}
		inv, ok := ts.preConcat(pts).invert()
		if !ok {
			return
		}
		pa := &painter{dst: pm, src: &pattern{src: n.raster, inv: inv}, mask: m}
		pa.fillPath(rectPath(x, y, nw, nh).transform(ts))
		return
	}
	t := n.vector
	iw, ih := roundSize(t.w), roundSize(t.h)
	nw, nh := fitViewBox(iw, ih, n.view, n.slice)
	var vts transform
	if n.slice {
		dx, dy := (nw-n.view.width())/2, (nh-n.view.height())/2
		vts = transform{sx: nw / iw, sy: nh / ih, tx: n.view.left - dx, ty: n.view.top - dy}
	} else {
		dx := n.view.left + (n.view.width()-nw)/2
		dy := n.view.top + (n.view.height()-nh)/2
		vts = transform{sx: nw / iw, sy: nh / ih, tx: dx, ty: dy}
	}
	sub := newPixmap(pm.w, pm.h)
	t.render(ts.preConcat(vts), sub)
	var m *mask
	if n.slice {
		m = rectMask(pm.w, pm.h, n.view, ts)
	}
	pm.drawPixmap(sub, 0, 0, m)
}
