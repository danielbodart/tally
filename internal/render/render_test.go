package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/render/textwidth"
	"github.com/danielbodart/tally/internal/theme"
)

// replay gives the widths the TS measured, and fails on a call the TS
// did not make.
type replay struct {
	t      testing.TB
	widths map[string]float64
}

func key(text string, size float64, weight int, ls float64) string {
	b, _ := json.Marshal([]any{text, size, weight, ls})
	return string(b)
}

func newReplay(t testing.TB) *replay {
	var ws []struct {
		Text          string  `json:"text"`
		Size          float64 `json:"size"`
		Weight        int     `json:"weight"`
		LetterSpacing float64 `json:"letterSpacing"`
		Width         float64 `json:"width"`
	}
	golden.JSON(t, "widths.json", &ws)
	r := &replay{t: t, widths: map[string]float64{}}
	for _, w := range ws {
		r.widths[key(w.Text, w.Size, w.Weight, w.LetterSpacing)] = w.Width
	}
	return r
}

func (r *replay) Width(text string, size float64, weight int, ls float64) float64 {
	w, ok := r.widths[key(text, size, weight, ls)]
	if !ok {
		r.t.Errorf("the TS did not measure %q %v %d %v", text, size, weight, ls)
	}
	return w
}

func checkSVG(t *testing.T, r Renderer) {
	cases := goldenCases(t)
	names := map[string]bool{}
	for _, c := range cases {
		names[c.name] = true
		want := golden.SVG(t, c.name)
		if got := c.svg(r); got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, clip(got, want), clip(want, got))
		}
	}
	// Every golden case that is not from `tally render` has a view here.
	for _, c := range golden.Cases(t) {
		if !names[c.Name] && !strings.HasPrefix(c.Name, "render/") {
			t.Errorf("no view for golden case %s", c.Name)
		}
	}
}

// clip shows a from a little before the first byte that differs from b.
func clip(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	s := max(0, i-60)
	e := min(len(a), i+80)
	return fmt.Sprintf("...%s...", a[s:e])
}

// The golden files were drawn with the layout of the TypeScript tally,
// so these tests draw with theme.Original(), not with the defaults.

// G1 with the TS's own widths.
func TestSVGIsTheTSWithReplayedWidths(t *testing.T) {
	checkSVG(t, Renderer{M: newReplay(t), Layout: theme.Original()})
}

// G1 with the Go measure.
func TestSVGIsTheTSWithTextwidth(t *testing.T) {
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	checkSVG(t, Renderer{M: m, Layout: theme.Original()})
}

func TestVectors(t *testing.T) {
	var v struct {
		Balance []struct {
			Position float64 `json:"position"`
			Balance  struct {
				Left, Right, Marker float64
			} `json:"balance"`
		} `json:"balance"`
		FitLabel []struct {
			Label    string  `json:"label"`
			MaxWidth float64 `json:"maxWidth"`
			Fit      struct {
				Lines []string `json:"lines"`
				Size  float64  `json:"size"`
			} `json:"fit"`
		} `json:"fitLabel"`
		Ellipsize []struct {
			Text          string  `json:"text"`
			Size          float64 `json:"size"`
			Weight        int     `json:"weight"`
			MaxWidth      float64 `json:"maxWidth"`
			LetterSpacing float64 `json:"letterSpacing"`
			Result        string  `json:"result"`
		} `json:"ellipsize"`
	}
	golden.JSON(t, "vectors/render.json", &v)
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Balance {
		got := Balance(c.Position)
		if got.Left != c.Balance.Left || got.Right != c.Balance.Right || got.Marker != c.Balance.Marker {
			t.Errorf("Balance(%v) = %+v, want %+v", c.Position, got, c.Balance)
		}
	}
	for _, c := range v.FitLabel {
		lines, size := FitLabelIn(m, theme.Original().Key, c.Label, c.MaxWidth)
		if fmt.Sprint(lines) != fmt.Sprint(c.Fit.Lines) || size != c.Fit.Size {
			t.Errorf("FitLabel(%q, %v) = %q %v, want %q %v", c.Label, c.MaxWidth, lines, size, c.Fit.Lines, c.Fit.Size)
		}
	}
	for _, c := range v.Ellipsize {
		if got := Ellipsize(m, c.Text, c.Size, c.Weight, c.MaxWidth, c.LetterSpacing); got != c.Result {
			t.Errorf("Ellipsize(%q) = %q, want %q", c.Text, got, c.Result)
		}
	}
	t.Logf("%d balance, %d fitLabel, %d ellipsize vectors", len(v.Balance), len(v.FitLabel), len(v.Ellipsize))
}
