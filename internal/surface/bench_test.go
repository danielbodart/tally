package surface

import (
	"bytes"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/jpeg444"
	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/render/raster"
	"github.com/danielbodart/tally/internal/render/textwidth"
	"github.com/danielbodart/tally/internal/view"
)

// The work of one image for the deck: the SVG, the pixels and the JPEG.
// The configuration mode draws the keys again at each tick of a dial.

func benchDraw(b *testing.B, svg func(render.Renderer) string) {
	m, err := textwidth.New()
	if err != nil {
		b.Fatal(err)
	}
	rs, err := raster.New()
	if err != nil {
		b.Fatal(err)
	}
	r := render.Renderer{M: m}
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		img, err := rs.Rasterize(svg(r), 1)
		if err != nil {
			b.Fatal(err)
		}
		buf.Reset()
		if err := jpeg444.Encode(&buf, img); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkKeyImage(b *testing.B) {
	k := view.Key{Kind: view.KeyFace, Area: view.KeyArea{Inset: 3}, Face: view.Face{
		Icon: config.BuiltinIcon("headset"), Label: "Arctis Nova 3X", Sub: "Active", Tone: "active"}}
	benchDraw(b, func(r render.Renderer) string { return r.Key(k) })
}

func BenchmarkPanelImage(b *testing.B) {
	p := view.Panel{Kind: view.PanelNowPlaying, NowPlaying: view.NowPlaying{HasTrack: true, Track: view.Track{
		Status: "paused", Source: "Spotify", Title: "Everything In Its Right Place", Artist: "Radiohead", Progress: 0.4, HasProgress: true}}}
	benchDraw(b, func(r render.Renderer) string { return r.Panel(p) })
}

func BenchmarkValuePanelImage(b *testing.B) {
	p := view.Panel{Kind: view.PanelValue, Value: view.Value{Caption: "Label size", Value: "18px", Was: "was 17px",
		HasBar: true, Fraction: 0.3, Base: 0.28, Hint: "press: reset", Range: "8px – 40px"}}
	benchDraw(b, func(r render.Renderer) string { return r.Panel(p) })
}

// The SVG alone, which the sender makes for every slot after a layout
// change to see if the image changed.
func BenchmarkKeySVG(b *testing.B) {
	m, err := textwidth.New()
	if err != nil {
		b.Fatal(err)
	}
	r := render.Renderer{M: m}
	k := view.Key{Kind: view.KeyFace, Face: view.Face{Icon: config.BuiltinIcon("headset"), Label: "Arctis Nova 3X", Sub: "Active", Tone: "active"}}
	b.ReportAllocs()
	for b.Loop() {
		_ = r.Key(k)
	}
}
