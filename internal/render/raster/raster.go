// Package raster draws the SVG that package render writes, in pure Go,
// with the embedded fonts: golang.org/x/image/vector for paths and
// github.com/go-text/typesetting for text. It reads only the SVG subset
// that render writes. The gate is the pixels in testdata/golden/png.
package raster

import "image"

// Rasterizer draws SVG. It is safe for use by many goroutines.
type Rasterizer struct{}

// New parses the embedded fonts.
func New() (*Rasterizer, error) { panic("raster.New: not implemented yet (unit U3)") }

// Rasterize gives straight RGBA pixels of an SVG at a scale.
func (r *Rasterizer) Rasterize(svg string, scale float64) (*image.NRGBA, error) {
	panic("raster.Rasterize: not implemented yet (unit U3)")
}
