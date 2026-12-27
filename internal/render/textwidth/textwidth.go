// Package textwidth measures text with the embedded fonts, exactly as
// opentype.js getAdvanceWidth(text, size, {kerning: true}) did in the
// TypeScript tally: glyph advances, the default ligatures and GPOS pair
// kerning, summed in the same order, plus letter spacing over the gaps
// between code points. The gate is testdata/golden/widths.json.gz.
package textwidth

// Measurer measures text. It is safe for use by many goroutines.
type Measurer struct{}

// New parses the embedded fonts.
func New() (*Measurer, error) { panic("textwidth.New: not implemented yet (unit U3)") }

// Width gives the width in px of one line of text.
func (m *Measurer) Width(text string, size float64, weight int, letterSpacing float64) float64 {
	panic("textwidth.Width: not implemented yet (unit U3)")
}
