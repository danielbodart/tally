package raster

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// The SVG side: an XML element tree, and its conversion to a render tree
// as usvg and resvg 0.34 make it. Only the subset that package render
// writes (and the test covers) is read; anything else is an error, so
// that a new element cannot be lost without notice.

type element struct {
	name     string
	attrs    map[string]string
	children []*element
	text     string
	parent   *element
}

func parseXML(src string) (*element, error) {
	d := xml.NewDecoder(strings.NewReader(src))
	d.Strict = true
	var root, cur *element
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("raster: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			e := &element{name: t.Name.Local, attrs: map[string]string{}, parent: cur}
			for _, a := range t.Attr {
				e.attrs[a.Name.Local] = a.Value
			}
			if cur == nil {
				if root != nil {
					return nil, errors.New("raster: more than one root element")
				}
				root = e
			} else {
				cur.children = append(cur.children, e)
			}
			cur = e
		case xml.EndElement:
			cur = cur.parent
		case xml.CharData:
			if cur != nil {
				cur.text += string(t)
			}
		}
	}
	if root == nil || root.name != "svg" {
		return nil, errors.New("raster: no svg root element")
	}
	return root, nil
}

// attr gives an attribute, or the value of the nearest parent that has
// it for an inherited property.
func (e *element) attr(name string) (string, bool) {
	v, ok := e.attrs[name]
	return v, ok
}

func (e *element) inherited(name string) (string, bool) {
	for n := e; n != nil; n = n.parent {
		if v, ok := n.attrs[name]; ok {
			return v, true
		}
	}
	return "", false
}

// number parses an SVG number as svgtypes does (float64, then float32).
func number(s string) (float32, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "px")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("raster: bad number %q", s)
	}
	return float32(v), nil
}

func (e *element) num(name string, def float32) (float32, error) {
	v, ok := e.attrs[name]
	if !ok {
		return def, nil
	}
	return number(v)
}

// parseTransform reads translate, scale and matrix lists, in float64 as
// svgtypes does.
func parseTransform(s string) (transform, error) {
	a, b, c, d, e, f := 1.0, 0.0, 0.0, 1.0, 0.0, 0.0
	s = strings.TrimSpace(s)
	for s != "" {
		open := strings.IndexByte(s, '(')
		end := strings.IndexByte(s, ')')
		if open < 0 || end < open {
			return identity, fmt.Errorf("raster: bad transform %q", s)
		}
		name := strings.TrimSpace(s[:open])
		var args []float64
		for _, f := range strings.FieldsFunc(s[open+1:end], func(r rune) bool { return r == ' ' || r == ',' }) {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				return identity, fmt.Errorf("raster: bad transform %q", s)
			}
			args = append(args, v)
		}
		var na, nb, nc, nd, ne, nf float64
		switch {
		case name == "translate" && (len(args) == 1 || len(args) == 2):
			ty := 0.0
			if len(args) == 2 {
				ty = args[1]
			}
			na, nd, ne, nf = 1, 1, args[0], ty
		case name == "scale" && (len(args) == 1 || len(args) == 2):
			sy := args[0]
			if len(args) == 2 {
				sy = args[1]
			}
			na, nd = args[0], sy
		case name == "matrix" && len(args) == 6:
			na, nb, nc, nd, ne, nf = args[0], args[1], args[2], args[3], args[4], args[5]
		default:
			return identity, fmt.Errorf("raster: unsupported transform %q", name)
		}
		// svgtypes appends: ts = ts * new.
		a, b, c, d, e, f = a*na+c*nb, b*na+d*nb, a*nc+c*nd, b*nc+d*nd, a*ne+c*nf+e, b*ne+d*nf+f
		s = strings.TrimLeft(s[end+1:], " ,")
	}
	return transform{sx: float32(a), ky: float32(b), kx: float32(c), sy: float32(d), tx: float32(e), ty: float32(f)}, nil
}

// color is an sRGB colour.
type color struct{ r, g, b uint8 }

func parseColor(s string) (color, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "black":
		return color{}, nil
	case "white":
		return color{255, 255, 255}, nil
	}
	if len(s) == 7 && s[0] == '#' {
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err == nil {
			return color{uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
		}
	}
	if len(s) == 4 && s[0] == '#' {
		v, err := strconv.ParseUint(s[1:], 16, 16)
		if err == nil {
			r, g, b := uint8(v>>8&15), uint8(v>>4&15), uint8(v&15)
			return color{r * 17, g * 17, b * 17}, nil
		}
	}
	return color{}, fmt.Errorf("raster: unsupported colour %q", s)
}

// opacity parses an opacity, clamped to 0..1, and gives it as tiny-skia's
// to_u8 does.
func opacityU8(s string) (uint8, error) {
	v, err := number(s)
	if err != nil {
		return 0, err
	}
	v = max(0, min(1, v))
	return uint8(v*255 + 0.5), nil
}

type gradientStop struct {
	offset float32
	c      color
	a      float32
}

type linearGradient struct {
	x1, y1, x2, y2 float32
	userSpace      bool
	stops          []gradientStop
}

// paint is a fill or stroke paint.
type paint struct {
	c        color
	opacity  uint8
	gradient *linearGradient
}

// The render tree (resvg's tree.rs).

type node interface{ layerBBox() (rect, bool) }

type group struct {
	ts       transform
	clip     []*fillNode // the clip path, in the group's space
	children []node
	bbox     rect // the layer bbox, in the group's space
	hasBBox  bool
}

type fillNode struct {
	p     *path
	paint paint
	// bbox is the object bbox, with the text bbox for text.
	bbox rect
}

type strokeNode struct {
	p      *path
	paint  paint
	style  strokeStyle
	stroke rect // the bounds of the stroke outline
	hasOut bool
}

type imageNode struct {
	view   rect
	slice  bool
	raster *pixmap
	vector *tree
}

type tree struct {
	w, h     float32
	viewTs   transform
	children []node
}

func (g *group) layerBBox() (rect, bool) {
	if !g.hasBBox {
		return rect{}, false
	}
	return g.bbox.transform(g.ts), true
}

func (f *fillNode) layerBBox() (rect, bool) { return f.bbox, true }

func (s *strokeNode) layerBBox() (rect, bool) { return s.stroke, s.hasOut }

func (i *imageNode) layerBBox() (rect, bool) { return i.view, true }

func union(a rect, aok bool, b rect, bok bool) (rect, bool) {
	switch {
	case !aok:
		return b, bok
	case !bok:
		return a, aok
	}
	return rect{min(a.left, b.left), min(a.top, b.top), max(a.right, b.right), max(a.bottom, b.bottom)}, true
}

func newGroup(ts transform, children []node) *group {
	g := &group{ts: ts, children: children}
	for _, c := range children {
		b, ok := c.layerBBox()
		g.bbox, g.hasBBox = union(g.bbox, g.hasBBox, b, ok)
	}
	return g
}

// converter turns elements into render nodes.
type converter struct {
	fonts *fontSet
	root  *element
	ids   map[string]*element
}

func (r *Rasterizer) parseTree(src string) (*tree, error) {
	root, err := parseXML(src)
	if err != nil {
		return nil, err
	}
	c := &converter{fonts: r.fonts, root: root, ids: map[string]*element{}}
	var index func(e *element)
	index = func(e *element) {
		if id, ok := e.attrs["id"]; ok {
			c.ids[id] = e
		}
		for _, k := range e.children {
			index(k)
		}
	}
	index(root)
	w, err := root.num("width", 100)
	if err != nil {
		return nil, err
	}
	h, err := root.num("height", 100)
	if err != nil {
		return nil, err
	}
	t := &tree{w: w, h: h, viewTs: identity}
	if vb, ok := root.attrs["viewBox"]; ok {
		r, err := parseViewBox(vb)
		if err != nil {
			return nil, err
		}
		t.viewTs = viewBoxTransform(r, w, h)
	}
	t.children, err = c.children(root)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func parseViewBox(s string) (rect, error) {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' })
	if len(f) != 4 {
		return rect{}, fmt.Errorf("raster: bad viewBox %q", s)
	}
	var v [4]float32
	for i := range f {
		n, err := number(f[i])
		if err != nil {
			return rect{}, err
		}
		v[i] = n
	}
	return rect{v[0], v[1], v[0] + v[2], v[1] + v[3]}, nil
}

// viewBoxTransform is usvg's view_box_to_transform for xMidYMid meet.
func viewBoxTransform(vb rect, w, h float32) transform {
	sx := w / vb.width()
	sy := h / vb.height()
	s := min(sx, sy)
	x := -vb.left * s
	y := -vb.top * s
	nw := vb.width() * s
	nh := vb.height() * s
	x += (w - nw) / 2
	y += (h - nh) / 2
	return transform{sx: s, sy: s, tx: x, ty: y}
}

func (c *converter) children(e *element) ([]node, error) {
	var out []node
	for _, k := range e.children {
		n, err := c.element(k)
		if err != nil {
			return nil, err
		}
		out = append(out, n...)
	}
	return out, nil
}

func (c *converter) element(e *element) ([]node, error) {
	switch e.name {
	case "defs", "clipPath", "linearGradient", "stop", "title", "desc":
		return nil, nil
	case "g":
		return c.group(e)
	case "svg":
		return c.nestedSVG(e)
	case "rect", "circle", "path":
		return c.shape(e)
	case "text":
		return c.text(e)
	case "image":
		return c.image(e)
	}
	return nil, fmt.Errorf("raster: unsupported element <%s>", e.name)
}

func (c *converter) group(e *element) ([]node, error) {
	ts := identity
	if v, ok := e.attrs["transform"]; ok {
		var err error
		if ts, err = parseTransform(v); err != nil {
			return nil, err
		}
	}
	kids, err := c.children(e)
	if err != nil {
		return nil, err
	}
	if len(kids) == 0 {
		return nil, nil
	}
	g := newGroup(ts, kids)
	if v, ok := e.attrs["clip-path"]; ok {
		id := strings.TrimSuffix(strings.TrimPrefix(v, "url(#"), ")")
		cp := c.ids[id]
		if cp == nil || cp.name != "clipPath" {
			return nil, fmt.Errorf("raster: no clipPath %q", id)
		}
		for _, k := range cp.children {
			n, err := c.element(k)
			if err != nil {
				return nil, err
			}
			for _, x := range n {
				f, ok := x.(*fillNode)
				if !ok {
					return nil, errors.New("raster: unsupported clipPath content")
				}
				// A clip path fills with opaque black, whatever the fill.
				f.paint = paint{opacity: 255}
				g.clip = append(g.clip, f)
			}
		}
	}
	return []node{g}, nil
}

// nestedSVG is usvg's convert_svg: a group with a clip rectangle, and in
// it a group with the position and the viewBox transform.
func (c *converter) nestedSVG(e *element) ([]node, error) {
	x, err := e.num("x", 0)
	if err != nil {
		return nil, err
	}
	y, err := e.num("y", 0)
	if err != nil {
		return nil, err
	}
	_, hasW := e.attrs["width"]
	_, hasH := e.attrs["height"]
	if !hasW || !hasH {
		return nil, errors.New("raster: a nested svg needs a width and a height")
	}
	w, err := e.num("width", 0)
	if err != nil {
		return nil, err
	}
	h, err := e.num("height", 0)
	if err != nil {
		return nil, err
	}
	ts := identity.preTranslate(x, y)
	if vb, ok := e.attrs["viewBox"]; ok {
		r, err := parseViewBox(vb)
		if err != nil {
			return nil, err
		}
		ts = ts.preConcat(viewBoxTransform(r, w, h))
	}
	kids, err := c.children(e)
	if err != nil {
		return nil, err
	}
	if len(kids) == 0 {
		return nil, nil
	}
	inner := newGroup(ts, kids)
	outer := newGroup(identity, []node{inner})
	outer.clip = []*fillNode{{p: rectPath(x, y, w, h), paint: paint{opacity: 255}}}
	return []node{outer}, nil
}

func (c *converter) paint(e *element, which string) (paint, bool, error) {
	v, ok := e.inherited(which)
	if !ok {
		if which == "stroke" {
			return paint{}, false, nil
		}
		v = "#000000"
	}
	v = strings.TrimSpace(v)
	if v == "none" {
		return paint{}, false, nil
	}
	op := uint8(255)
	if o, ok := e.inherited(which + "-opacity"); ok {
		var err error
		if op, err = opacityU8(o); err != nil {
			return paint{}, false, err
		}
	}
	if strings.HasPrefix(v, "url(#") {
		id := strings.TrimSuffix(strings.TrimPrefix(v, "url(#"), ")")
		g, err := c.gradient(id)
		if err != nil {
			return paint{}, false, err
		}
		return paint{opacity: op, gradient: g}, true, nil
	}
	col, err := parseColor(v)
	if err != nil {
		return paint{}, false, err
	}
	return paint{c: col, opacity: op}, true, nil
}

func (c *converter) gradient(id string) (*linearGradient, error) {
	e := c.ids[id]
	if e == nil || e.name != "linearGradient" {
		return nil, fmt.Errorf("raster: no linearGradient %q", id)
	}
	g := &linearGradient{x2: 1}
	var err error
	for _, a := range []struct {
		name string
		v    *float32
	}{{"x1", &g.x1}, {"y1", &g.y1}, {"x2", &g.x2}, {"y2", &g.y2}} {
		if s, ok := e.attrs[a.name]; ok {
			if *a.v, err = number(s); err != nil {
				return nil, err
			}
		}
	}
	g.userSpace = e.attrs["gradientUnits"] == "userSpaceOnUse"
	var last float32
	for _, s := range e.children {
		if s.name != "stop" {
			continue
		}
		off, err := s.num("offset", 0)
		if err != nil {
			return nil, err
		}
		off = max(last, max(0, min(1, off)))
		last = off
		col, err := parseColor(s.attrs["stop-color"])
		if err != nil {
			return nil, err
		}
		a := float32(1)
		if o, ok := s.attrs["stop-opacity"]; ok {
			if a, err = number(o); err != nil {
				return nil, err
			}
		}
		g.stops = append(g.stops, gradientStop{offset: off, c: col, a: a})
	}
	if len(g.stops) < 2 {
		return nil, fmt.Errorf("raster: linearGradient %q needs two stops", id)
	}
	return g, nil
}

func (c *converter) shape(e *element) ([]node, error) {
	var p *path
	switch e.name {
	case "rect":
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
		rx, err := e.num("rx", 0)
		if err != nil {
			return nil, err
		}
		ry, err := e.num("ry", rx)
		if err != nil {
			return nil, err
		}
		if _, ok := e.attrs["rx"]; !ok {
			rx = ry
		}
		rx = min(rx, w/2)
		ry = min(ry, h/2)
		if math.Abs(float64(rx)) < 1e-30 {
			p = rectPath(x, y, w, h)
		} else {
			b := newPathBuilder()
			b.moveTo(x+rx, y)
			b.lineTo(x+w-rx, y)
			arcFrom(b, rx, ry, x+w, y+ry)
			b.lineTo(x+w, y+h-ry)
			arcFrom(b, rx, ry, x+w-rx, y+h)
			b.lineTo(x+rx, y+h)
			arcFrom(b, rx, ry, x, y+h-ry)
			b.lineTo(x, y+ry)
			arcFrom(b, rx, ry, x+rx, y)
			b.close()
			p = b.finish()
		}
	case "circle":
		cx, err := e.num("cx", 0)
		if err != nil {
			return nil, err
		}
		cy, err := e.num("cy", 0)
		if err != nil {
			return nil, err
		}
		r, err := e.num("r", 0)
		if err != nil {
			return nil, err
		}
		if !(r > 0) {
			return nil, nil
		}
		b := newPathBuilder()
		b.moveTo(cx+r, cy)
		arcFrom(b, r, r, cx, cy+r)
		arcFrom(b, r, r, cx-r, cy)
		arcFrom(b, r, r, cx, cy-r)
		arcFrom(b, r, r, cx+r, cy)
		b.close()
		p = b.finish()
	case "path":
		p = parsePathData(e.attrs["d"])
	}
	if p == nil {
		return nil, nil
	}
	if _, ok := e.attrs["transform"]; ok {
		return nil, errors.New("raster: a transform on a shape is not supported; use a group")
	}
	return c.paths(e, p)
}

func arcFrom(b *pathBuilder, rx, ry, x, y float32) {
	last, _ := b.lastPoint()
	arcTo(b, float64(last.x), float64(last.y), float64(rx), float64(ry), 0, false, true, float64(x), float64(y))
}

// paths gives the fill and the stroke of a shape, as resvg's path.rs.
func (c *converter) paths(e *element, p *path) ([]node, error) {
	var out []node
	fill, hasFill, err := c.paint(e, "fill")
	if err != nil {
		return nil, err
	}
	b := p.bounds()
	if hasFill && b.width() != 0 && b.height() != 0 {
		out = append(out, &fillNode{p: p, paint: fill, bbox: b})
	}
	stroke, hasStroke, err := c.paint(e, "stroke")
	if err != nil {
		return nil, err
	}
	if hasStroke {
		st := strokeStyle{width: 1, miterLimit: 4}
		if v, ok := e.inherited("stroke-width"); ok {
			if st.width, err = number(v); err != nil {
				return nil, err
			}
		}
		switch v, _ := e.inherited("stroke-linecap"); v {
		case "", "butt":
		case "round":
			st.cap = capRound
		case "square":
			st.cap = capSquare
		default:
			return nil, fmt.Errorf("raster: bad stroke-linecap %q", v)
		}
		switch v, _ := e.inherited("stroke-linejoin"); v {
		case "", "miter":
		case "round":
			st.join = joinRound
		case "bevel":
			st.join = joinBevel
		default:
			return nil, fmt.Errorf("raster: bad stroke-linejoin %q", v)
		}
		if st.width > 0 {
			sn := &strokeNode{p: p, paint: stroke, style: st}
			if o := strokePath(p, st, 10); o != nil {
				sn.stroke, sn.hasOut = o.bounds(), true
			}
			out = append(out, sn)
		}
	}
	return out, nil
}
