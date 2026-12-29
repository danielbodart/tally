package render_test

import (
	"bytes"
	"fmt"

	"github.com/danielbodart/tally/look/jpeg444"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// This draws one key of the deck: a view to SVG, the SVG to pixels, and
// the pixels to the JPEG that the deck takes.
func Example() {
	m, err := textwidth.New()
	if err != nil {
		panic(err)
	}
	ras, err := raster.New()
	if err != nil {
		panic(err)
	}
	icon, _ := theme.IconOf("mic")
	r := render.Renderer{M: m, Layout: theme.Defaults()}
	svg := r.Key(view.Key{Kind: view.KeyFace, Face: view.Face{Icon: &icon, Label: "Mic", Sub: "live", Tone: "active"}})

	img, err := ras.Rasterize(svg, 1)
	if err != nil {
		panic(err)
	}
	var jpeg bytes.Buffer
	if err := jpeg444.Encode(&jpeg, img); err != nil {
		panic(err)
	}
	fmt.Println(img.Bounds().Dx(), "x", img.Bounds().Dy(), "px")
	// Output: 120 x 120 px
}
