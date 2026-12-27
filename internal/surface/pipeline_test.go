package surface

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/render/raster"
	"github.com/danielbodart/tally/internal/render/textwidth"
	"github.com/danielbodart/tally/internal/view"
)

// TestRealPipeline sends a key and a panel through the real measurer,
// rasterizer and JPEG encoder.
func TestRealPipeline(t *testing.T) {
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.s.r, h.s.rs = render.Renderer{M: m}, rs
	d := newDeck("/dev/hidraw3")
	h.o.plug(d)
	h.run()
	defer h.end()
	next(t, d.calls)
	next(t, d.calls)
	h.s.DrawKey(0, view.Key{Kind: view.KeyFace, Face: view.Face{Label: "Mic", Sub: "Live", Tone: "live"}})
	h.s.DrawPanel(3, view.Panel{Kind: view.PanelLevel, Last: true, Level: view.Level{Label: "Volume", Value: 42, HasValue: true}})
	for range 2 {
		w := next(t, d.writes)
		img, err := jpeg.Decode(bytes.NewReader(w.jpeg))
		if err != nil {
			t.Fatal(err)
		}
		want := image.Rect(0, 0, 120, 120)
		if w.key < 0 {
			want = image.Rect(0, 0, 200, 100)
			if w.rect != image.Rect(600, 0, 800, 100) {
				t.Errorf("panel 3 at %v", w.rect)
			}
		}
		if img.Bounds() != want {
			t.Errorf("size %v, want %v", img.Bounds(), want)
		}
	}
	if got := h.logs.get(); len(got) != 1 {
		t.Errorf("logs %q", got)
	}
}
