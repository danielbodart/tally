package raster

import (
	"fmt"
	"strings"

	"github.com/danielbodart/tally/look/fonts"
	"github.com/danielbodart/tally/look/render/internal/sfnt"
)

// Text, as usvg-text-layout 0.34 lays it out: rustybuzz shaping (here
// sfnt.Shape), one cluster for each run of glyphs with the same cluster
// index, letter spacing after every cluster but the last, and the glyph
// outlines moved to the baseline at (x, y).

type fontSet struct {
	byWeight map[int]*sfnt.Font
	family   string
}

func newFontSet() (*fontSet, error) {
	fs := &fontSet{byWeight: map[int]*sfnt.Font{}, family: fonts.Family}
	for _, w := range fonts.Weights() {
		data, ok := fonts.TTF(w)
		if !ok {
			return nil, fmt.Errorf("raster: no font of weight %d", w)
		}
		f, err := sfnt.Parse(data)
		if err != nil {
			return nil, err
		}
		fs.byWeight[w] = f
	}
	return fs, nil
}

// font picks the face for a weight, as fontdb's CSS matching does for
// the weights that exist.
func (fs *fontSet) font(weight int) *sfnt.Font {
	if f, ok := fs.byWeight[weight]; ok {
		return f
	}
	best, bestD := 0, 1<<30
	for w := range fs.byWeight {
		d := w - weight
		if d < 0 {
			d = -d
		}
		if d < bestD || (d == bestD && w > best) {
			best, bestD = w, d
		}
	}
	return fs.byWeight[best]
}

type outlineBuilder struct{ b *pathBuilder }

func (o outlineBuilder) MoveTo(x, y float32)         { o.b.moveTo(x, y) }
func (o outlineBuilder) LineTo(x, y float32)         { o.b.lineTo(x, y) }
func (o outlineBuilder) QuadTo(x1, y1, x, y float32) { o.b.quadTo(x1, y1, x, y) }
func (o outlineBuilder) Close()                      { o.b.close() }

func (c *converter) text(e *element) ([]node, error) {
	if len(e.children) > 0 {
		return nil, fmt.Errorf("raster: <text> with child elements is not supported")
	}
	if _, ok := e.attrs["transform"]; ok {
		return nil, fmt.Errorf("raster: a transform on text is not supported; use a group")
	}
	if fam, ok := e.inherited("font-family"); ok {
		fam = strings.Trim(strings.TrimSpace(fam), `'"`)
		if fam != c.fonts.family {
			return nil, fmt.Errorf("raster: unknown font-family %q", fam)
		}
	}
	text := collapseSpaces(e.text)
	if text == "" {
		return nil, nil
	}
	x, err := e.num("x", 0)
	if err != nil {
		return nil, err
	}
	y, err := e.num("y", 0)
	if err != nil {
		return nil, err
	}
	size := float32(12)
	if v, ok := e.inherited("font-size"); ok {
		if size, err = number(v); err != nil {
			return nil, err
		}
	}
	weight := 400
	if v, ok := e.inherited("font-weight"); ok {
		switch v {
		case "normal":
		case "bold":
			weight = 700
		default:
			n, err := number(v)
			if err != nil {
				return nil, err
			}
			weight = int(n)
		}
	}
	var ls float32
	if v, ok := e.inherited("letter-spacing"); ok && v != "normal" {
		if ls, err = number(v); err != nil {
			return nil, err
		}
	}
	fill, hasFill, err := c.paint(e, "fill")
	if err != nil {
		return nil, err
	}
	if !hasFill {
		return nil, nil
	}
	f := c.fonts.font(weight)
	p, bbox, ok := layoutText(f, text, x, y, size, ls)
	if !ok {
		return nil, nil
	}
	return []node{&fillNode{p: p, paint: fill, bbox: bbox}}, nil
}

// collapseSpaces is usvg's default xml:space handling: new lines and tabs
// become spaces, runs of spaces become one, and the ends are trimmed.
func collapseSpaces(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	var b strings.Builder
	prev := false
	for _, r := range s {
		if r == ' ' {
			if prev {
				continue
			}
			prev = true
		} else {
			prev = false
		}
		b.WriteRune(r)
	}
	return strings.Trim(b.String(), " ")
}

type cluster struct {
	p       *path
	advance float32
}

func layoutText(f *sfnt.Font, text string, x, y, size, ls float32) (*path, rect, bool) {
	glyphs := f.Shape(text)
	sx := size / float32(f.UnitsPerEm())
	var clusters []cluster
	for i := 0; i < len(glyphs); {
		j := i
		for j < len(glyphs) && glyphs[j].Cluster == glyphs[i].Cluster {
			j++
		}
		b := newPathBuilder()
		var gx, width float32
		for _, g := range glyphs[i:j] {
			gb := newPathBuilder()
			if f.Outline(g.ID, outlineBuilder{gb}) {
				if o := gb.finish(); o != nil {
					ts := scale(1, -1).preScale(sx, sx).preTranslate(gx+float32(g.XOffset), float32(g.YOffset))
					b.pushPath(o.transform(ts))
				}
			}
			gx += float32(g.XAdvance)
			if w := float32(g.XAdvance) * sx; w > width {
				width = w
			}
		}
		clusters = append(clusters, cluster{p: b.finish(), advance: width})
		i = j
	}
	if ls != 0 {
		for i := range clusters {
			if i != len(clusters)-1 {
				clusters[i].advance += ls
			}
			if !(clusters[i].advance > 0) {
				clusters[i].advance = 0
				clusters[i].p = nil
			}
		}
	}
	ascent := float32(f.Ascender()) * sx
	descent := float32(f.Descender()) * sx
	out := newPathBuilder()
	var cx float32
	bb, hasBB := rect{}, false
	for _, cl := range clusters {
		ts := identity.preTranslate(cx, 0)
		if cl.p != nil {
			out.pushPath(cl.p.transform(ts))
		}
		adv := cl.advance
		if adv <= 0 {
			adv = 1
		}
		r := rect{0, -ascent, adv, -ascent + (ascent - descent)}.transform(ts)
		bb, hasBB = union(bb, hasBB, r, true)
		cx += cl.advance
	}
	p := out.finish()
	if p == nil || !hasBB {
		return nil, rect{}, false
	}
	textTs := identity.preTranslate(x, y)
	p = p.transform(textTs)
	bb = bb.transform(textTs)
	b := p.bounds()
	bb, _ = union(bb, true, b, true)
	return p, bb, true
}
