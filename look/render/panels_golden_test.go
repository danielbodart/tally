package render

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/view"
)

// The panels of the list dial and of the strip came after the TS, so
// their golden files are Go's own: testdata/<dir>/<name>.svg, drawn with
// theme.Defaults() and the real font widths, and a PNG at scale 2 to
// look at. To record them again after a planned change, run the test
// with TALLY_UPDATE_GOLDEN=1 and look at the PNG files.

type goldenPanel struct {
	name  string
	panel view.Panel
}

func checkPanelGoldens(t *testing.T, dir string, cases []goldenPanel, draw func(view.Panel) string) {
	t.Helper()
	update := os.Getenv("TALLY_UPDATE_GOLDEN") != ""
	var rs *raster.Rasterizer
	if update {
		var err error
		if rs, err = raster.New(); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range cases {
		got := draw(c.panel)
		path := filepath.Join("testdata", dir, c.name+".svg")
		if update {
			if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o666); err != nil {
				t.Fatal(err)
			}
			img, err := rs.Rasterize(got, 2)
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			if err := png.Encode(&b, img); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join("testdata", dir, c.name+".png"), b.Bytes(), 0o666); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s differs from %s:\n%s", c.name, path, clip(got, string(want)))
		}
	}
}

func TestListPanelsAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	list := func(l view.List) view.Panel { return view.Panel{Kind: view.PanelList, List: l} }
	checkPanelGoldens(t, "list", []goldenPanel{
		{"now", list(view.List{Caption: "Input", Index: 0, Count: 6, Cur: "Sky", CurNow: true, Next: "Google TV"})},
		{"browsing", list(view.List{Caption: "Input", Index: 2, Count: 6, Prev: "Google TV", Cur: "Blu-ray", Next: "Switch", Browsing: true})},
		{"browsing-near-now", list(view.List{Caption: "Input", Index: 1, Count: 6, Prev: "Sky", PrevNow: true, Cur: "Google TV", Next: "Blu-ray", Browsing: true})},
		{"last", list(view.List{Caption: "Input", Index: 5, Count: 6, Prev: "PlayStation", Cur: "A very long input name that does not fit", Browsing: true})},
		{"empty", list(view.List{Caption: "Input", Empty: "offline"})},
	}, r.Panel)
}

// Text from outside cannot break the strip: control characters, bytes
// that are not UTF-8 and markup still give a picture.
func TestStripDrawsHostileText(t *testing.T) {
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	r := Renderer{M: measurer(t)}
	s := view.Strip{Title: "a\x00<b>", Count: 1}
	s.Steps[0] = view.StripStep{Name: "cmd \x01\x1f\x7f", Status: view.StepFailed, Detail: "\x1b[31mno\x07 \xff\xfe</text>&\"'\tend\n"}
	got := r.Strip(s)
	if strings.ContainsAny(got, "\x00\x01\x07\x1b\x1f\x7f\t\n") || strings.Contains(got, "\xff") {
		t.Fatalf("raw text in the SVG: %q", got)
	}
	if _, err := rs.Rasterize(got, 1); err != nil {
		t.Fatal(err)
	}
}

func TestTextPanelsAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	text := func(x view.Text) view.Panel { return view.Panel{Kind: view.PanelText, Text: x} }
	checkPanelGoldens(t, "text", []goldenPanel{
		{"back", text(view.Text{Caption: "Inputs", Text: "Back", Hint: "Push for the inputs"})},
		{"long", text(view.Text{Caption: "Inputs", Text: "A text that is much too long", Hint: "A hint that is much too long for the panel"})},
	}, r.Panel)
}
