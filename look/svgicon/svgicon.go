// Package svgicon reads an icon from the text of an SVG file, for a key
// face. The icon has one colour: the face draws it in the colour of its
// tone, as it draws the built-in icons. Thus a logo in one colour, or a
// line icon from a set such as Lucide, looks like a built-in icon.
//
// Parse reads a small part of SVG: the shapes path, rect, circle,
// ellipse, line, polyline and polygon, in groups. It ignores the colours
// of the file, and the stroke width: the face sets them. Anything that
// it cannot draw the same is an error, not a different picture: other
// elements, a transform, a clip path, a mask, a filter, a gradient, the
// evenodd fill rule, or more than one colour.
package svgicon

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// MaxBytes is the largest SVG text that Parse reads.
const MaxBytes = 64 * 1024

const svgNS = "http://www.w3.org/2000/svg"

// paint is the inherited state of an element.
type paint struct {
	fill, stroke, fillRule string
}

// Icon is the paths of an icon, as theme.Icon holds them.
type Icon struct {
	// D is the stroked shapes. Solid is the filled shapes, one path on
	// each line.
	D, Solid string
	// ViewBox is the grid: min x, min y, width and height. The zero
	// ViewBox is the 24-unit grid at 0, 0.
	ViewBox [4]float64
}

// Parse gives the icon of an SVG text. Only the paths stay: comments,
// titles, metadata, editor data and spaces do not. The stroked shapes go in D and
// the filled shapes in Solid, one path on each line. The viewBox of the
// root (else its width and height) becomes the ViewBox of the icon; a
// 24-unit grid at 0, 0 gives the zero ViewBox.
func Parse(data []byte) (Icon, error) {
	if len(data) > MaxBytes {
		return Icon{}, fmt.Errorf("larger than %d KiB", MaxBytes/1024)
	}
	p := parser{colours: map[string]bool{}}
	if err := p.read(data); err != nil {
		return Icon{}, err
	}
	if len(p.colours) > 1 {
		var cs []string
		for c := range p.colours {
			cs = append(cs, c)
		}
		slices.Sort(cs)
		return Icon{}, fmt.Errorf("more than one colour (%s); an SVG icon has one colour, so use a PNG for a logo in colour",
			strings.Join(cs, ", "))
	}
	if len(p.strokes) == 0 && len(p.fills) == 0 {
		return Icon{}, errors.New("draws nothing")
	}
	icon := Icon{D: strings.Join(p.strokes, " "), Solid: strings.Join(p.fills, "\n"), ViewBox: p.viewBox}
	if icon.ViewBox == [4]float64{0, 0, 24, 24} {
		icon.ViewBox = [4]float64{}
	}
	return icon, nil
}

type parser struct {
	viewBox        [4]float64
	strokes, fills []string
	colours        map[string]bool
}

func (p *parser) read(data []byte) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	var stack []paint
	skip := 0 // the depth inside an element that draws nothing
	root := true
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("not SVG: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 {
				skip++
				continue
			}
			if root {
				if t.Name.Local != "svg" || (t.Name.Space != svgNS && t.Name.Space != "") {
					return errors.New("not SVG: the root is not <svg>")
				}
				root = false
				if err := p.root(t); err != nil {
					return err
				}
				st, hidden, err := inherit(paint{fill: "#000000", stroke: "none", fillRule: "nonzero"}, t)
				if err != nil {
					return err
				}
				if hidden {
					return errors.New("draws nothing")
				}
				stack = append(stack, st)
				continue
			}
			if t.Name.Space != svgNS && t.Name.Space != "" {
				skip = 1 // Editor data, such as Inkscape's.
				continue
			}
			switch t.Name.Local {
			case "title", "desc", "metadata", "defs", "style":
				skip = 1
				continue
			case "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
			default:
				return fmt.Errorf("<%s> is not supported", t.Name.Local)
			}
			st, hidden, err := inherit(stack[len(stack)-1], t)
			if err != nil {
				return err
			}
			if hidden {
				skip = 1
				continue
			}
			stack = append(stack, st)
			if t.Name.Local != "g" {
				if err := p.shape(t, st); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			stack = stack[:len(stack)-1]
		}
	}
	if root {
		return errors.New("not SVG: no <svg>")
	}
	return nil
}

// root reads the grid of the root element.
func (p *parser) root(t xml.StartElement) error {
	if vb, ok := attr(t, "viewBox"); ok {
		f := strings.FieldsFunc(vb, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' })
		if len(f) != 4 {
			return fmt.Errorf("bad viewBox %q", vb)
		}
		for i, s := range f {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
				return fmt.Errorf("bad viewBox %q", vb)
			}
			p.viewBox[i] = v
		}
	} else {
		w, werr := length(t, "width")
		h, herr := length(t, "height")
		if werr != nil || herr != nil {
			return errors.New("no viewBox, and no width and height")
		}
		p.viewBox = [4]float64{0, 0, w, h}
	}
	if !(p.viewBox[2] > 0) || !(p.viewBox[3] > 0) {
		return errors.New("the viewBox has no area")
	}
	return nil
}

// inherit gives the paint of an element, and tells if it is hidden.
func inherit(parent paint, t xml.StartElement) (paint, bool, error) {
	props := map[string]string{}
	for _, a := range t.Attr {
		if a.Name.Space == "" {
			props[a.Name.Local] = strings.TrimSpace(a.Value)
		}
	}
	if s, ok := props["style"]; ok {
		for _, decl := range strings.Split(s, ";") {
			k, v, ok := strings.Cut(decl, ":")
			if ok {
				props[strings.TrimSpace(k)] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
			}
		}
	}
	for _, k := range []string{"transform", "clip-path", "mask", "filter"} {
		if v, ok := props[k]; ok && v != "none" {
			return paint{}, false, fmt.Errorf("<%s> has %s; it is not supported", t.Name.Local, k)
		}
	}
	if props["display"] == "none" || props["visibility"] == "hidden" {
		return paint{}, true, nil
	}
	st := parent
	for _, k := range []string{"fill", "stroke"} {
		v, ok := props[k]
		if !ok || v == "inherit" {
			continue
		}
		c, err := colour(v)
		if err != nil {
			return paint{}, false, fmt.Errorf("<%s> %s: %w", t.Name.Local, k, err)
		}
		if k == "fill" {
			st.fill = c
		} else {
			st.stroke = c
		}
	}
	if v, ok := props["fill-rule"]; ok && v != "inherit" {
		st.fillRule = v
	}
	return st, false, nil
}

// colour gives a paint value in one spelling: "none", "currentcolor" or
// a colour in lower case, with #RGB as #RRGGBB.
func colour(v string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(v))
	switch {
	case c == "none" || c == "transparent":
		return "none", nil
	case strings.HasPrefix(c, "url("):
		return "", errors.New("a gradient or a pattern is not supported")
	case c == "black":
		return "#000000", nil
	case c == "white":
		return "#ffffff", nil
	case len(c) == 4 && c[0] == '#':
		return "#" + strings.Repeat(c[1:2], 2) + strings.Repeat(c[2:3], 2) + strings.Repeat(c[3:4], 2), nil
	}
	return c, nil
}

// shape adds the path of a shape to the strokes, the fills or both.
func (p *parser) shape(t xml.StartElement, st paint) error {
	d, err := pathOf(t)
	if err != nil {
		return err
	}
	if d == "" {
		return nil
	}
	// A line has no inside to fill.
	if st.fill != "none" && t.Name.Local != "line" {
		if st.fillRule == "evenodd" {
			return fmt.Errorf("<%s> has fill-rule evenodd; it is not supported", t.Name.Local)
		}
		p.fills = append(p.fills, d)
		p.colour(st.fill)
	}
	if st.stroke != "none" {
		p.strokes = append(p.strokes, d)
		p.colour(st.stroke)
	}
	return nil
}

func (p *parser) colour(c string) {
	if c != "currentcolor" {
		p.colours[c] = true
	}
}

// pathOf gives the path data of a shape, in absolute coordinates at its
// start, so that it can follow another path.
func pathOf(t xml.StartElement) (string, error) {
	n := func(name string) (float64, error) {
		v, ok := attr(t, name)
		if !ok {
			return 0, nil
		}
		return number(v, name)
	}
	var vals [6]float64
	get := func(names ...string) error {
		for i, name := range names {
			v, err := n(name)
			if err != nil {
				return fmt.Errorf("<%s> %w", t.Name.Local, err)
			}
			vals[i] = v
		}
		return nil
	}
	switch t.Name.Local {
	case "path":
		d, _ := attr(t, "d")
		return absoluteStart(strings.TrimSpace(d))
	case "rect":
		if err := get("x", "y", "width", "height", "rx", "ry"); err != nil {
			return "", err
		}
		x, y, w, h, rx, ry := vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]
		_, hasRX := attr(t, "rx")
		_, hasRY := attr(t, "ry")
		if hasRX && !hasRY {
			ry = rx
		} else if hasRY && !hasRX {
			rx = ry
		}
		if !(w > 0) || !(h > 0) {
			return "", nil
		}
		rx, ry = math.Min(math.Max(rx, 0), w/2), math.Min(math.Max(ry, 0), h/2)
		if rx == 0 || ry == 0 {
			return "M" + f(x) + " " + f(y) + "h" + f(w) + "v" + f(h) + "h" + f(-w) + "z", nil
		}
		arc := func(dx, dy float64) string { return "a" + f(rx) + " " + f(ry) + " 0 0 1 " + f(dx) + " " + f(dy) }
		return "M" + f(x+rx) + " " + f(y) + "h" + f(w-2*rx) + arc(rx, ry) + "v" + f(h-2*ry) + arc(-rx, ry) +
			"h" + f(2*rx-w) + arc(-rx, -ry) + "v" + f(2*ry-h) + arc(rx, -ry) + "z", nil
	case "circle":
		if err := get("cx", "cy", "r"); err != nil {
			return "", err
		}
		return ellipse(vals[0], vals[1], vals[2], vals[2]), nil
	case "ellipse":
		if err := get("cx", "cy", "rx", "ry"); err != nil {
			return "", err
		}
		return ellipse(vals[0], vals[1], vals[2], vals[3]), nil
	case "line":
		if err := get("x1", "y1", "x2", "y2"); err != nil {
			return "", err
		}
		return "M" + f(vals[0]) + " " + f(vals[1]) + "L" + f(vals[2]) + " " + f(vals[3]), nil
	case "polyline", "polygon":
		pts, _ := attr(t, "points")
		var nums []string
		for _, s := range strings.FieldsFunc(pts, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' }) {
			v, err := number(s, "points")
			if err != nil {
				return "", fmt.Errorf("<%s> %w", t.Name.Local, err)
			}
			nums = append(nums, f(v))
		}
		if len(nums) < 4 || len(nums)%2 != 0 {
			return "", fmt.Errorf("<%s> bad points %q", t.Name.Local, pts)
		}
		d := "M" + nums[0] + " " + nums[1] + "L" + strings.Join(nums[2:], " ")
		if t.Name.Local == "polygon" {
			d += "z"
		}
		return d, nil
	}
	return "", nil
}

func ellipse(cx, cy, rx, ry float64) string {
	if !(rx > 0) || !(ry > 0) {
		return ""
	}
	r := f(rx) + " " + f(ry)
	return "M" + f(cx-rx) + " " + f(cy) + "a" + r + " 0 1 0 " + f(2*rx) + " 0a" + r + " 0 1 0 " + f(-2*rx) + " 0z"
}

// absoluteStart gives path data that starts with an absolute move. A
// first "m" is absolute in SVG, but not after another path. Its other
// pairs are relative lines, so they follow an "m0 0".
func absoluteStart(d string) (string, error) {
	if !strings.HasPrefix(d, "m") {
		if d != "" && d[0] != 'M' {
			return "", fmt.Errorf("<path> d does not start with a move: %.20q", d)
		}
		return d, nil
	}
	rest := d[1:]
	x, rest, ok := pathNumber(rest)
	if !ok {
		return "", fmt.Errorf("<path> bad d: %.20q", d)
	}
	y, rest, ok := pathNumber(rest)
	if !ok {
		return "", fmt.Errorf("<path> bad d: %.20q", d)
	}
	return "M" + x + " " + y + "m0 0 " + rest, nil
}

// pathNumber reads one number of path data, after spaces and a comma.
func pathNumber(s string) (num, rest string, ok bool) {
	i := 0
	for i < len(s) && strings.IndexByte(" \t\r\n,", s[i]) >= 0 {
		i++
	}
	start := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i, digits = i+1, digits+1
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i, digits = i+1, digits+1
		}
	}
	if digits == 0 {
		return "", s, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && s[j] >= '0' && s[j] <= '9' {
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			i = j
		}
	}
	return s[start:i], s[i:], true
}

func attr(t xml.StartElement, name string) (string, bool) {
	for _, a := range t.Attr {
		if a.Name.Space == "" && a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

// length reads a width or a height: a number, with "px" or no unit.
func length(t xml.StartElement, name string) (float64, error) {
	v, ok := attr(t, name)
	if !ok {
		return 0, errors.New("no " + name)
	}
	return number(v, name)
}

func number(v, name string) (float64, error) {
	s := strings.TrimSuffix(strings.TrimSpace(v), "px")
	x, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(x, 0) || math.IsNaN(x) {
		return 0, fmt.Errorf("bad %s %q", name, v)
	}
	return x, nil
}

func f(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
