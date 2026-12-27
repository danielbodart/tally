// Package render turns views into SVG text, byte for byte as the
// TypeScript tally wrote it (src/render/*.ts, the deck overview of
// src/render.ts and the calibration panels of src/calibrate.ts). The SVG
// is also the cache key of the deck: an equal SVG is not sent again.
// Text widths come from a Measurer; pixels come from a Rasterizer.
package render

import (
	"image"

	"github.com/danielbodart/tally/internal/view"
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
}

// Key gives a key's image: the face in the key area of a 120 x 120 image.
func (r Renderer) Key(k view.Key) string { panic("render.Key: not implemented yet (unit U3)") }

// Face gives a face alone, as size x size (tally render --faces).
func (r Renderer) Face(f view.Face, size int) string {
	panic("render.Face: not implemented yet (unit U3)")
}

// Panel gives an LCD panel, 200 x 100, with the warn border if set.
func (r Renderer) Panel(p view.Panel) string { panic("render.Panel: not implemented yet (unit U3)") }

// Deck gives the deck overview of `tally render` (deck.png) from 8 key
// images and 4 panel images.
func (r Renderer) Deck(keys [8]string, panels [4]string) string {
	panic("render.Deck: not implemented yet (unit U3)")
}

// FitLabel gives the label (upper case) in at most two lines that fit
// maxWidth, and the size that makes them fit.
func FitLabel(m Measurer, label string, maxWidth float64) (lines []string, size float64) {
	panic("render.FitLabel: not implemented yet (unit U3)")
}

// Ellipsize cuts text to fit maxWidth, with "…" if cut.
func Ellipsize(m Measurer, text string, size float64, weight int, maxWidth, letterSpacing float64) string {
	panic("render.Ellipsize: not implemented yet (unit U3)")
}
