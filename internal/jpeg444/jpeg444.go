// Package jpeg444 encodes baseline JPEG with 4:4:4 sampling (no colour
// subsampling), as jpeg-js did for the TypeScript tally at quality 100.
// The standard library's encoder always uses 4:2:0, which smears
// saturated colours at key size.
package jpeg444

import (
	"image"
	"io"
)

// Encode writes img at quality 100. It takes the R, G and B of each
// pixel as they are and ignores alpha, as the deck path of the TS did
// (no blend over black).
func Encode(w io.Writer, img *image.NRGBA) error {
	panic("jpeg444.Encode: not implemented yet (unit U3)")
}
