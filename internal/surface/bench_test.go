package surface

import (
	"bytes"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/look/jpeg444"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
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

// The strip of the AV deck: the parts of a controls view, and of the
// big volume view. The controls of a change are two rows of blocks.
func stripRows() (view.Row, view.Row) {
	icon := func(n string) *theme.Icon { i, _ := theme.IconOf(n); return &i }
	row := func(names ...string) view.Row {
		r := view.Row{Count: 1 + len(names)}
		r.Blocks[0] = view.Block{Kind: view.BlockControls, Span: 2, Caption: "Blu-ray", Label: "Transport", Pos: "1/4", On: -1, Pressed: -1}
		for i, n := range names {
			r.Blocks[i+1] = view.Block{Kind: view.BlockButton, Start: 2 + i, Span: 1, Label: n, Icon: icon(n), On: -1, Pressed: -1}
		}
		return r
	}
	return row("rewind", "play-pause", "fast-forward", "stop", "previous", "next"),
		row("back", "left", "up", "ok", "down", "right")
}

// One part of the controls, from the SVG to the JPEG: the cost of each
// panel at the start of a slide, and of a change with "change": "none".
func BenchmarkStripControls(b *testing.B) {
	row, _ := stripRows()
	c := view.Controls{Row: row}
	benchDraw(b, func(r render.Renderer) string {
		c.Part = (c.Part + 1) % 4
		return r.Panel(view.Panel{Kind: view.PanelControls, Controls: c})
	})
}

// One frame of a slide of panels 2 to 4, as the sender makes it after the
// first frame: the images of the two rows are in the cache, so the frame
// only moves pixels and encodes one JPEG of 600 x 100.
func BenchmarkSlideFrame(b *testing.B) {
	m, err := textwidth.New()
	if err != nil {
		b.Fatal(err)
	}
	rs, err := raster.New()
	if err != nil {
		b.Fatal(err)
	}
	from, to := stripRows()
	s := New(&opener{}, render.Renderer{M: m}, rs, 70, nil, nil)
	d := newDeck("/dev/hidraw3")
	d.writes = make(chan write, 1)
	s.deck = d
	go func() {
		for range d.writes {
		}
	}()
	defer close(d.writes)
	frame := func(shift float64) view.Frame {
		var f view.Frame
		for i := range view.Panels {
			f.Panels[i] = view.Panel{Kind: view.PanelControls, Controls: view.Controls{Row: to, Part: i}}
			f.From[i] = view.Panel{Kind: view.PanelControls, Controls: view.Controls{Row: from, Part: i}}
			f.Moving[i] = i > 0
		}
		f.Shift, f.Dir = shift, 1
		return f
	}
	s.DrawStrip(frame(0.01))
	if err := s.sendStrip(d); err != nil {
		b.Fatal(err)
	}
	n := 0
	b.ReportAllocs()
	for b.Loop() {
		n++
		s.DrawStrip(frame(float64(n%98+1) / 100))
		if err := s.sendStrip(d); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStripBigVolume(b *testing.B) {
	v := view.Big{Kind: view.BigLevel, Caption: "Volume", Value: "46", Unit: "%", Fraction: 0.46, Detail: "-34 dB", Hint: "Push: mute", Left: 0.5}
	benchDraw(b, func(r render.Renderer) string {
		v.Part = (v.Part + 1) % 4
		return r.Panel(view.Panel{Kind: view.PanelBig, Big: v})
	})
}
