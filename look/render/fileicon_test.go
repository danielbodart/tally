package render

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/svgicon"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// An icon from an SVG file draws in the colour of the tone, its grid
// fitted to the icon box. Its comments and its title do not reach the
// face: only its paths do.
func TestSVGFileIcon(t *testing.T) {
	parsed, err := svgicon.Parse([]byte(`<!-- Licence: some text --><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 24">` +
		`<title>Wide</title><path d="M0 0h48v24H0z"/><circle cx="24" cy="12" r="6" fill="none" stroke="#000"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	icon := theme.Icon{D: parsed.D, Solid: parsed.Solid, ViewBox: parsed.ViewBox}
	got := iconSVG(icon, 10, 20, 54, 2, "#E9EAEC")
	// 48 units in 54 px: scale 1.125, the stroke 4 units wide, centred
	// down by (54 − 27) / 2.
	want := `<g transform="translate(10 33.5) scale(1.125)"><path d="M18 12a6 6 0 1 0 12 0a6 6 0 1 0 -12 0z" fill="none" stroke="#E9EAEC"` +
		` stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/><path d="M0 0h48v24H0z" fill="#E9EAEC" stroke="none"/></g>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	face := Renderer{M: measurer(t)}.Face(view.Face{Icon: &icon, Label: "Sky", Tone: "idle"}, 120)
	for _, no := range []string{"Licence", "<!--", "Wide"} {
		if strings.Contains(face, no) {
			t.Errorf("%q reaches the face: %s", no, face)
		}
	}
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rs.Rasterize(face, 1); err != nil {
		t.Fatal(err)
	}
}

// A PNG icon shows as it is, in the icon box.
func TestPNGFileIcon(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	icon := theme.Icon{Image: "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())}
	face := Renderer{M: measurer(t)}.Face(view.Face{Icon: &icon, Label: "Sky", Tone: "dim"}, 120)
	if !strings.Contains(face, `<image href="data:image/png;base64,`) || !strings.Contains(face, `width="54" height="54"/>`) {
		t.Fatalf("no image: %s", face)
	}
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	px, err := rs.Rasterize(face, 1)
	if err != nil {
		t.Fatal(err)
	}
	// The middle of the icon box is white: the PNG, not the dim tone.
	if r, g, bl, _ := px.At(60, 40).RGBA(); r>>8 < 250 || g>>8 < 250 || bl>>8 < 250 {
		t.Errorf("the icon box is %v, not white", px.At(60, 40))
	}
}
