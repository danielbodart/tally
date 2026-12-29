// Package textwidth measures text with the embedded fonts, exactly as
// opentype.js getAdvanceWidth(text, size, {kerning: true}) did in the
// TypeScript tally: glyph advances and GPOS pair kerning, summed in the
// same order, plus letter spacing over the gaps between code points. The
// gate is testdata/golden/widths.json.gz.
//
// opentype.js 2.0.2 applies no Latin ligatures in this call: its
// updateFeatures reads the feature list as options and so drops "liga".
// So this package applies none either.
package textwidth

import (
	"fmt"

	"github.com/danielbodart/tally/look/fonts"
	"github.com/danielbodart/tally/look/render/internal/sfnt"
)

// Measurer measures text. It is safe for use by many goroutines.
type Measurer struct {
	byWeight map[int]*sfnt.Font
}

// New parses the embedded fonts.
func New() (*Measurer, error) {
	m := &Measurer{byWeight: map[int]*sfnt.Font{}}
	for _, w := range fonts.Weights() {
		data, _ := fonts.TTF(w)
		f, err := sfnt.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("font of weight %d: %w", w, err)
		}
		m.byWeight[w] = f
	}
	return m, nil
}

// Font gives the parsed font of a weight, or nil.
func (m *Measurer) Font(weight int) *sfnt.Font { return m.byWeight[weight] }

// Width gives the width in px of one line of text. A weight with no font
// panics, as the TS threw "no font of weight".
func (m *Measurer) Width(text string, size float64, weight int, letterSpacing float64) float64 {
	f := m.byWeight[weight]
	if f == nil {
		panic(fmt.Sprintf("no font of weight %d", weight))
	}
	glyphs := make([]uint16, 0, len(text))
	for _, r := range text {
		glyphs = append(glyphs, f.GlyphIndex(r))
	}
	// The same operations, in the same order, as forEachGlyph.
	scale := 1 / float64(f.UnitsPerEm()) * size
	x := 0.0
	for i, g := range glyphs {
		if a := f.Advance(g); a != 0 {
			x += float64(a) * scale
		}
		if i < len(glyphs)-1 {
			x += float64(f.Kern(g, glyphs[i+1])) * scale
		}
	}
	return x + letterSpacing*size*float64(max(0, len(glyphs)-1))
}
