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

func stripSteps(steps ...view.StripStep) ([view.MaxStripSteps]view.StripStep, int) {
	var out [view.MaxStripSteps]view.StripStep
	n := copy(out[:], steps)
	return out, n
}

func stripCases() []goldenPanel {
	st := func(name string, s view.StepStatus) view.StripStep { return view.StripStep{Name: name, Status: s} }
	errSteps, errN := stripSteps(st("denon.power on", view.StepDone), st("denon.input SAT/CBL", view.StepFailed),
		st("cec.on projector", view.StepSkipped), st("ir.send sky power", view.StepSkipped))
	runSteps, runN := stripSteps(st("denon.power on", view.StepDone), st("denon.input SAT/CBL", view.StepDone),
		st("cec.on projector", view.StepRunning), st("ir.send sky power", view.StepPending))
	oneSteps, oneN := stripSteps(st("denon.volume +1", view.StepFailed))
	var many [view.MaxStripSteps]view.StripStep
	for i := range many {
		many[i] = st("step number "+string(rune('1'+i)), view.StepDone)
	}
	many[5].Status, many[6].Status, many[7].Status = view.StepRunning, view.StepPending, view.StepPending
	strip := func(s view.Strip) view.Panel { return view.Panel{Kind: view.PanelStrip, Strip: s} }
	return []goldenPanel{
		{"error", strip(view.Strip{Kind: view.StripError, Title: "Sky", Steps: errSteps, Count: errN, Total: errN, Focus: 1,
			Reason: "denon playroom is offline"})},
		{"error-one-step", strip(view.Strip{Kind: view.StripError, Title: "Volume", Steps: oneSteps, Count: oneN, Total: oneN, Focus: 0,
			Reason: "a very long reason that the receiver gave, much too long for the rest of the strip to hold in one line"})},
		{"progress", strip(view.Strip{Kind: view.StripProgress, Title: "Sky", Steps: runSteps, Count: runN, Total: runN, Focus: 2})},
		{"progress-many", strip(view.Strip{Kind: view.StripProgress, Title: "Movie night", Steps: many, Count: 8, Total: 11, Focus: 5})},
	}
}

// The strip views as one image each, and each part as the panels draw
// it: the four parts side by side are the one image.
func TestStripViewsAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	checkPanelGoldens(t, "strip", stripCases(), func(p view.Panel) string { return r.Strip(p.Strip) })
	for _, c := range stripCases() {
		whole := r.Strip(c.panel.Strip)
		for part := 0; part < 4; part++ {
			c.panel.Strip.Part = part
			got := r.Panel(c.panel)
			if !strings.Contains(got, inner(whole)[len(`<rect width="800" height="100" fill="#050506"/>`):]) {
				t.Fatalf("%s part %d does not hold the strip", c.name, part)
			}
		}
	}
}

// Text from outside cannot break the strip: control characters, bytes
// that are not UTF-8 and markup still give a picture.
func TestStripDrawsHostileText(t *testing.T) {
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	r := Renderer{M: measurer(t)}
	s := view.Strip{Kind: view.StripError, Title: "a\x00<b>", Total: 1, Count: 1, Focus: 0,
		Reason: "\x1b[31mno\x07 \xff\xfe</text>&\"'\tend\n"}
	s.Steps[0] = view.StripStep{Name: "cmd \x01\x1f\x7f", Status: view.StepFailed}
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
