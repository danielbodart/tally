package render

import (
	"image"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/render/raster"
	"github.com/danielbodart/tally/internal/render/textwidth"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

func measurer(t *testing.T) *textwidth.Measurer {
	t.Helper()
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// bigger is a layout with a larger icon and larger text.
func bigger() theme.Layout {
	l := theme.Defaults()
	l.Key.Icon = 48
	l.Key.Label = 21
	l.Key.Sub = 16
	l.Key.LabelWeight = 700
	l.Panel.Big = 36
	l.Panel.Caption = 15
	l.Panel.Now.Title = 22
	return l
}

func sampleFaces() []view.Face {
	return []view.Face{
		{Icon: icon("speaker"), Label: "Speakers", Sub: "Ready", Tone: "idle"},
		{Icon: icon("fade-to-black"), Label: "Fade to black", Sub: "Black", Tone: "alert"},
		{Icon: icon("headset"), Label: "Arctis Nova 3X", Sub: "Active", Tone: "active"},
		{Icon: icon("play"), Label: "Media", Sub: "No player", Tone: "dim"},
	}
}

func samplePanels() []view.Panel {
	return []view.Panel{
		{Kind: view.PanelLevel, Level: view.Level{Label: "Volume", Value: 100, HasValue: true, Badge: true}},
		{Kind: view.PanelBalance, Balance: view.Balance{Left: "Voices", Right: "Music", Position: -40, HasPosition: true}},
		{Kind: view.PanelNowPlaying, NowPlaying: view.NowPlaying{HasTrack: true, Track: view.Track{
			Status: "paused", Source: "Spotify", Title: "A long title that does not fit", Artist: "Artist", Progress: 0.4, HasProgress: true,
		}}},
		{Kind: view.PanelBlank, Last: true},
	}
}

func TestZeroLayoutIsTheDefault(t *testing.T) {
	m := measurer(t)
	zero, def := Renderer{M: m}, Renderer{M: m, Layout: theme.Defaults()}
	for _, f := range sampleFaces() {
		if zero.Face(f, 120) != def.Face(f, 120) {
			t.Errorf("%s: the zero layout differs from the default", f.Label)
		}
	}
	for _, p := range samplePanels() {
		if zero.Panel(p) != def.Panel(p) {
			t.Errorf("panel %v: the zero layout differs from the default", p.Kind)
		}
	}
}

func TestBiggerLayoutChangesTheSVG(t *testing.T) {
	m := measurer(t)
	r := Renderer{M: m, Layout: bigger()}
	f := sampleFaces()[0]
	got := r.Face(f, 120)
	for _, want := range []string{
		`scale(2)`,                         // a 48 px icon on the 24-unit grid
		`font-size="21" font-weight="700"`, // the label
		`font-size="16" font-weight="500"`, // the state word
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if def := (Renderer{M: m}).Face(f, 120); def == got {
		t.Error("the bigger layout gives the default SVG")
	}
	level := r.Panel(samplePanels()[0])
	if !strings.Contains(level, `font-size="36" font-weight="700"`) || !strings.Contains(level, `font-size="15" font-weight="600"`) {
		t.Errorf("the level panel does not use the layout: %s", level)
	}
}

func TestFitLabelInStillWraps(t *testing.T) {
	m := measurer(t)
	k := bigger().Key
	maxWidth := 120 - 2*k.Padding
	lines, size := FitLabelIn(m, k, "FADE TO BLACK", maxWidth)
	if len(lines) != 2 {
		t.Fatalf("got %q at %v, want two lines", lines, size)
	}
	if size > k.Label || size < k.MinLabel {
		t.Errorf("size %v, want from %v to %v", size, k.MinLabel, k.Label)
	}
	for _, l := range lines {
		if w := m.Width(l, size, k.LabelWeight, theme.Key.LetterSpacing); w > maxWidth {
			t.Errorf("%q is %v px, more than %v", l, w, maxWidth)
		}
	}
	// A larger minimum stops the label from going smaller than it.
	k.MinLabel = k.Label
	if _, size := FitLabelIn(m, k, "FADE TO BLACK", maxWidth); size != k.Label {
		t.Errorf("size %v, want %v", size, k.Label)
	}
}

// ink gives the box of the pixels that are not the background colour.
func ink(img *image.NRGBA, bg [3]uint8, inside image.Rectangle) image.Rectangle {
	box := image.Rectangle{}
	for y := inside.Min.Y; y < inside.Max.Y; y++ {
		for x := inside.Min.X; x < inside.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			d := max(absDiff(c.R, bg[0]), absDiff(c.G, bg[1]), absDiff(c.B, bg[2]))
			if d > 40 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

func absDiff(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

func hexRGB(s string) [3]uint8 {
	var v [3]uint8
	for i := range v {
		var n uint8
		for _, c := range s[1+2*i : 3+2*i] {
			n <<= 4
			switch {
			case c >= '0' && c <= '9':
				n |= uint8(c - '0')
			case c >= 'A' && c <= 'F':
				n |= uint8(c - 'A' + 10)
			case c >= 'a' && c <= 'f':
				n |= uint8(c - 'a' + 10)
			}
		}
		v[i] = n
	}
	return v
}

// The pixels of the bigger faces stay inside the padding and are
// centred from left to right. From top to bottom the design centres the
// icon box and the cap height, not the ink, so the ink is not checked.
func TestBiggerFacesFitAndAreCentred(t *testing.T) {
	m := measurer(t)
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	l := bigger()
	r := Renderer{M: m, Layout: l}
	pad := int(l.Key.Padding)
	for _, f := range sampleFaces() {
		img, err := rs.Rasterize(r.Face(f, 120), 1)
		if err != nil {
			t.Fatal(err)
		}
		tone, _ := theme.ToneOf(f.Tone)
		// Look inside the corners, so the rounded corners are not ink.
		box := ink(img, hexRGB(tone.BG), image.Rect(4, 4, 116, 116))
		if box.Empty() {
			t.Fatalf("%s: no ink", f.Label)
		}
		if box.Min.X < pad-1 || box.Min.Y < pad-1 || box.Max.X > 120-pad+1 || box.Max.Y > 120-pad+1 {
			t.Errorf("%s: ink %v is outside the padding %d", f.Label, box, pad)
		}
		left, right := box.Min.X, 120-box.Max.X
		if d := left - right; d < -2 || d > 2 {
			t.Errorf("%s: ink %v is not centred: %d px left, %d px right", f.Label, box, left, right)
		}
		t.Logf("%s: ink %v", f.Label, box)
	}
}
