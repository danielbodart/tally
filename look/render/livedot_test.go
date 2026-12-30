package render

import (
	"image/color"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

func liveDotLayout(level string) theme.Layout {
	l := theme.Defaults()
	l.SetLiveStyle(theme.LiveOutline)
	l.Key.LiveDot = true
	l.Colors.Level = level
	return l
}

// The live dot sits before the state word, in the middle of its caps.
// The dot and the word are one group in the centre of the face.
func TestLiveDotBeforeTheWord(t *testing.T) {
	m := measurer(t)
	l := liveDotLayout("")
	got := Renderer{M: m, Layout: l}.Face(view.Face{Icon: &theme.Icon{D: "M4 4h16v16H4z"}, Sub: "Live", Tone: "active"}, 120)
	k := l.Key
	w := m.Width("LIVE", k.Sub, k.SubWeight, k.LetterSpacing)
	r, gap := liveDotR*k.Sub, liveDotGap*k.Sub
	x := (120 - (2*r + gap + w)) / 2
	dot := `<circle cx="` + jsfmt.N(x+r) + `" cy="`
	if !strings.Contains(got, dot) || !strings.Contains(got, `r="3.6" fill="#2BD46A"/>`) {
		t.Fatalf("no dot %s...r=3.6 in the level colour: %s", dot, got)
	}
	if !strings.Contains(got, `<text x="`+jsfmt.N(x+2*r+gap)+`"`) {
		t.Errorf("the word does not follow the dot at %s: %s", jsfmt.N(x+2*r+gap), got)
	}
	// The middle of the caps of the word.
	b := attrAfter(t, got, `<text x="`+jsfmt.N(x+2*r+gap)+`" y="`)
	c := attrAfter(t, got, dot)
	if d := b - c - capHeight(k.Sub)/2; d > 0.01 || d < -0.01 {
		t.Errorf("dot at y %v, baseline %v: not the middle of the caps", c, b)
	}
}

// The dot has the level colour of the theme, so it follows the preset
// and theme.colors.level. Its size follows subSize.
func TestLiveDotFollowsTheTheme(t *testing.T) {
	m := measurer(t)
	l := liveDotLayout("#22B8E6")
	l.Key.Sub = 8.5
	got := Renderer{M: m, Layout: l}.Face(view.Face{Label: "Sky", Sub: "Live", Tone: "active"}, 120)
	if !strings.Contains(got, `r="1.8" fill="#22B8E6"/>`) {
		t.Errorf("no dot of r 1.8 in #22B8E6: %s", got)
	}
}

// Only a key in the active tone in the outline style, with a state
// word, gets the dot. The fill style and liveDot false draw no dot.
func TestLiveDotOnlyOnALiveWord(t *testing.T) {
	m := measurer(t)
	on := Renderer{M: m, Layout: liveDotLayout("")}
	off := liveDotLayout("")
	off.Key.LiveDot = false
	fill := liveDotLayout("")
	fill.SetLiveStyle(theme.LiveFill)
	cases := map[string]struct {
		r    Renderer
		face view.Face
	}{
		"no word":    {on, view.Face{Label: "Sky", Tone: "active"}},
		"on tone":    {on, view.Face{Label: "Sky", Sub: "On", Tone: "on"}},
		"alert":      {on, view.Face{Label: "Sky", Sub: "Alert", Tone: "alert"}},
		"idle":       {on, view.Face{Label: "Sky", Sub: "Ready", Tone: "idle"}},
		"failed":     {on, view.Face{Label: "Sky", Sub: "Live", Tone: "active", Warn: true}},
		"fill style": {Renderer{M: m, Layout: fill}, view.Face{Label: "Sky", Sub: "Live", Tone: "active"}},
		"no liveDot": {Renderer{M: m, Layout: off}, view.Face{Label: "Sky", Sub: "Live", Tone: "active"}},
		"on a cover": {on, view.Face{Label: "Sky", Sub: "Live", Tone: "active", HasBackground: true, Background: view.Background{Image: "data:,"}}},
	}
	for name, c := range cases {
		if got := c.r.Face(c.face, 120); strings.Contains(got, "<circle") {
			t.Errorf("%s: a dot: %s", name, got)
		}
	}
}

// The PNG path draws the dot: the rasteriser fills the circle.
func TestLiveDotInThePNG(t *testing.T) {
	m := measurer(t)
	svg := Renderer{M: m, Layout: liveDotLayout("")}.Face(view.Face{Label: "Sky", Sub: "Live", Tone: "active"}, 120)
	cx, cy := attrAfter(t, svg, `<circle cx="`), attrAfter(t, svg, `" cy="`)
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	img, err := rs.Rasterize(svg, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := img.NRGBAAt(int(cx), int(cy))
	if want := (color.NRGBA{R: 0x2B, G: 0xD4, B: 0x6A, A: 0xFF}); got != want {
		t.Errorf("pixel at the dot = %v, want %v", got, want)
	}
}

// attrAfter reads the number that follows the first prefix in s, up to
// the next quote.
func attrAfter(t *testing.T, s, prefix string) float64 {
	t.Helper()
	i := strings.Index(s, prefix)
	if i < 0 {
		t.Fatalf("no %s in %s", prefix, s)
	}
	rest := s[i+len(prefix):]
	v, err := strconv.ParseFloat(rest[:strings.Index(rest, `"`)], 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A key that runs has the dot in the colour of its word, with the same
// option, also in the fill style. A failure has none.
func TestTheDotOfAKeyThatRuns(t *testing.T) {
	l := theme.Defaults()
	l.Key.LiveDot = true
	r := Renderer{M: measurer(t), Layout: l}
	f := view.Face{Label: "Sky", Sub: view.RunningWord, Tone: theme.RunningTone}
	dot := `fill="` + l.Colors.RunningColor() + `"/>`
	if got := r.Face(f, 120); !strings.Contains(got, "<circle") || !strings.Contains(got, dot) {
		t.Errorf("no dot: %s", got)
	}
	f.Warn = true
	if got := r.Face(f, 120); strings.Contains(got, "<circle") {
		t.Errorf("a failure has a dot: %s", got)
	}
}
