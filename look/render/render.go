// Package render turns views into SVG text, byte for byte as the
// TypeScript tally wrote it (src/render/*.ts, the deck overview of
// src/render.ts and the calibration panels of src/calibrate.ts). The SVG
// is also the cache key of the deck: an equal SVG is not sent again.
// Text widths come from a Measurer; pixels come from a Rasterizer.
package render

import (
	"image"
	"strings"
	"unicode/utf8"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// Measurer gives the width of a line of text in px, as opentype.js
// getAdvanceWidth with kerning gave it, plus letterSpacing (em) × size
// for each gap between code points.
type Measurer interface {
	Width(text string, size float64, weight int, letterSpacing float64) float64
}

// Rasterizer draws an SVG of this package at a scale.
type Rasterizer interface {
	// Rasterize gives straight (not premultiplied) RGBA pixels, as
	// resvg-js's pixels gave them.
	Rasterize(svg string, scale float64) (*image.NRGBA, error)
}

// Renderer writes the SVG of views.
type Renderer struct {
	M Measurer
	// Layout gives the sizes of the faces and panels. The zero Layout is
	// theme.Defaults().
	Layout theme.Layout
}

// layout gives the Layout to draw with.
func (r Renderer) layout() theme.Layout {
	if r.Layout == (theme.Layout{}) {
		return theme.Defaults()
	}
	return r.Layout
}

// lcd gives the strip's colours, with the theme's main colours.
func (r Renderer) lcd() theme.LCDTokens { return r.layout().Colors.LCD() }

// Key gives a key's image: the face in the key area of a 120 x 120 image.
func (r Renderer) Key(k view.Key) string {
	switch k.Kind {
	case view.KeyFace:
		return keyImageSVG(r.Face(k.Face, FaceSize(k.Area)), k.Area)
	case view.KeyCalibration:
		return keyImageSVG(calibrationSVG(FaceSize(k.Area)), k.Area)
	}
	return blankKeySVG()
}

// Face gives a face alone, as size x size (tally render --faces). The
// design is laid out on the 120 px key and scaled as one to the size.
func (r Renderer) Face(f view.Face, size int) string { return r.WideFace(f, size, size) }

// WideFace is Face for a key that is wider than it is high. The icon and
// the words are in the middle, as large as on a square key of that height.
func (r Renderer) WideFace(f view.Face, width, height int) string {
	k := jsfmt.RoundTo(float64(height)/float64(theme.KeySize), 1e6)
	design := float64(theme.KeySize)
	if width != height {
		design = jsfmt.RoundTo(float64(width)/k, 100)
	}
	drawn := r.design(f, design)
	if width == theme.KeySize && height == theme.KeySize {
		return drawn
	}
	return svg(num(width), num(height), `<g transform="scale(`+jsfmt.String(k)+`)">`+inner(drawn)+`</g>`)
}

// Panel gives an LCD panel, 200 x 100, with the warn border if set.
func (r Renderer) Panel(p view.Panel) string {
	switch p.Kind {
	case view.PanelCalibration:
		return r.calibrationPanel(p.Calibration.Index, p.Calibration.Area)
	case view.PanelTestPattern:
		return r.testPattern()
	case view.PanelStrip:
		return r.stripPart(p.Strip)
	case view.PanelControls:
		return r.ControlsPart(p.Controls)
	case view.PanelBig:
		return r.BigPart(p.Big)
	}
	s := r.panel(p)
	if p.Warn {
		// The same text as DialControl.svg() in src/engine.ts.
		s = strings.TrimSuffix(s, "</svg>") +
			`<rect x="1" y="1" width="198" height="98" rx="4" fill="none" stroke="` + r.layout().Colors.WarnColor() + `" stroke-width="2"/></svg>`
	}
	return s
}

// Deck gives the deck overview of `tally render` (deck.png) from 8 key
// images and 4 panel images: the keys over the LCD strip, as the deck
// looks from the front.
func (r Renderer) Deck(keys [8]string, panels [4]string) string {
	const gap, pad = 24.0, 32.0
	width := pad*2 + 4*120 + 3*gap
	lcdScale := (width - 2*pad) / float64(theme.LCD().Width)
	lcdHeight := float64(theme.LCD().Height) * lcdScale
	height := pad*2 + 2*120 + gap + gap + lcdHeight
	var b strings.Builder
	b.WriteString(`<rect width="` + jsfmt.String(width) + `" height="` + jsfmt.String(height) + `" rx="24" fill="#1A1B1E"/>`)
	for i, k := range keys {
		x := pad + float64(i%4)*(120+gap)
		y := pad + float64(i/4)*(120+gap)
		b.WriteString(`<svg x="` + jsfmt.String(x) + `" y="` + jsfmt.String(y) + `" width="120" height="120" viewBox="0 0 120 120">` + inner(k) + `</svg>`)
	}
	top := pad + 2*120 + 2*gap
	b.WriteString(`<g transform="translate(` + jsfmt.String(pad) + ` ` + jsfmt.String(top) + `) scale(` + jsfmt.String(lcdScale) + `)">`)
	for i, p := range panels {
		b.WriteString(`<svg x="` + num(i*theme.LCD().Segment) + `" y="0" width="` + num(theme.LCD().Segment) + `" height="` + num(theme.LCD().Height) + `">` + inner(p) + `</svg>`)
	}
	b.WriteString("</g>")
	return svg(jsfmt.String(width), jsfmt.String(height), b.String())
}

// ---------------------------------------------------------------------------
// SVG helpers (svg.ts).

func num(i int) string { return jsfmt.String(float64(i)) }

// esc replaces & < > " ' with their numeric character references. It
// drops what an SVG cannot hold: control characters (a tab becomes a
// space) and bytes that are not UTF-8. So text from outside, such as the
// error output of a command, cannot break the picture.
func esc(text string) string {
	if !strings.ContainsAny(text, `&<>"'`) && plainText(text) {
		return text
	}
	var b strings.Builder
	for i, r := range text {
		switch r {
		case utf8.RuneError:
			if _, n := utf8.DecodeRuneInString(text[i:]); n == 1 {
				continue
			}
			b.WriteRune(r)
		case '\t':
			b.WriteByte(' ')
		case '&':
			b.WriteString("&#38;")
		case '<':
			b.WriteString("&#60;")
		case '>':
			b.WriteString("&#62;")
		case '"':
			b.WriteString("&#34;")
		case '\'':
			b.WriteString("&#39;")
		default:
			if r < 0x20 || r == 0x7f {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// plainText tells if text is UTF-8 with no control characters.
func plainText(text string) bool {
	for _, r := range text {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return false
		}
	}
	return true
}

type textRun struct {
	text          string
	x, baseline   float64
	size          float64
	weight        int
	fill          string
	letterSpacing float64
}

func textSVG(t textRun) string {
	ls := ""
	if t.letterSpacing != 0 {
		ls = ` letter-spacing="` + jsfmt.N(t.letterSpacing*t.size) + `"`
	}
	return `<text x="` + jsfmt.N(t.x) + `" y="` + jsfmt.N(t.baseline) + `" font-family="` + theme.FontFamily +
		`" font-size="` + jsfmt.N(t.size) + `" font-weight="` + num(t.weight) + `"` + ls + ` fill="` + t.fill + `">` + esc(t.text) + `</text>`
}

func svg(width, height, body string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="` + width + `" height="` + height +
		`" viewBox="0 0 ` + width + ` ` + height + `">` + body + `</svg>`
}

// inner strips the outer <svg ...> and </svg> of an SVG of this package.
func inner(s string) string {
	if strings.HasPrefix(s, "<svg") {
		if i := strings.IndexByte(s, '>'); i >= 0 {
			s = s[i+1:]
		}
	}
	return strings.TrimSuffix(s, "</svg>")
}

// capHeight is the height of a capital letter: Barlow's caps are 0.7 em.
func capHeight(size float64) float64 { return 0.7 * size }
