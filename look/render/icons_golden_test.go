package render

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The icons after the 13 of the TS tally: the AV deck's. Their golden
// files are Go's own, in testdata/icons, drawn with theme.Defaults():
// <name>.svg with a label and a state word, <name>-alone.svg with a
// state word only, and <name>-only.svg with the icon only. To record
// them again after a planned change, run the test with
// TALLY_UPDATE_GOLDEN=1. That also draws testdata/icons/sheet.png: every
// built-in icon in the native, night and colours presets, to look at.

const tsIcons = 13

func avIconFaces() []struct {
	name string
	face view.Face
} {
	var out []struct {
		name string
		face view.Face
	}
	for _, n := range theme.IconNames()[tsIcons:] {
		ic := icon(n)
		out = append(out,
			struct {
				name string
				face view.Face
			}{n, view.Face{Icon: ic, Label: n, Sub: "Sub", Tone: "idle"}},
			struct {
				name string
				face view.Face
			}{n + "-alone", view.Face{Icon: ic, Sub: "Live", Tone: "live"}},
			struct {
				name string
				face view.Face
			}{n + "-only", view.Face{Icon: ic, Tone: "idle"}})
	}
	return out
}

func TestAVIconsAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	update := os.Getenv("TALLY_UPDATE_GOLDEN") != ""
	for _, c := range avIconFaces() {
		got := r.Face(c.face, 120)
		if strings.Contains(got, "<!--") || strings.Contains(got, "License") || strings.Contains(got, "<title>") {
			t.Errorf("%s: the licence or the title of the file reaches the face", c.name)
		}
		path := filepath.Join("testdata", "icons", c.name+".svg")
		if update {
			if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o666); err != nil {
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
	if update {
		writeSheet(t, r)
	}
}

// A face with no label grows its icon: to IconAlone with a state word,
// and also into the room of the state word with none.
func TestTheIconGrowsWithNoLabel(t *testing.T) {
	r := Renderer{M: measurer(t)}
	for _, c := range []struct {
		face view.Face
		want string
	}{
		{view.Face{Icon: icon("home"), Label: "Home", Tone: "idle"}, "scale(2.25)"},
		{view.Face{Icon: icon("home"), Sub: "Live", Tone: "idle"}, "scale(3)"},
		{view.Face{Icon: icon("home"), Tone: "idle"}, "scale(3.8292)"},
	} {
		if got := r.Face(c.face, 120); !strings.Contains(got, c.want) {
			t.Errorf("%+v: no %s in %s", c.face, c.want, got)
		}
	}
	// theme.Original() keeps the icon of the TS tally.
	o := Renderer{M: measurer(t), Layout: theme.Original()}
	if got := o.Face(view.Face{Icon: icon("home"), Tone: "idle"}, 120); !strings.Contains(got, "scale(1.6667)") {
		t.Errorf("original: %s", got)
	}
}

// writeSheet draws every built-in icon in each preset: a block of ten
// columns for each preset.
func writeSheet(t *testing.T, r Renderer) {
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	const key, gap, cols = 120, 12, 10
	names := theme.IconNames()
	rowsPer := (len(names) + 1 + cols - 1) / cols
	presets := []string{"native", "night", "colours"}
	w := gap + cols*(key+gap)
	h := gap + len(presets)*(rowsPer*(key+gap)+gap)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.NRGBA{0x10, 0x10, 0x12, 255}}, image.Point{}, draw.Src)
	for pi, p := range presets {
		l := theme.Defaults()
		l.Colors = theme.Colors{Preset: p}
		pr := r
		pr.Layout = l
		faces := []view.Face{{Label: p, Sub: "preset", Tone: "dim"}}
		for _, n := range names {
			faces = append(faces, view.Face{Icon: icon(n), Label: n, Tone: "idle", Accent: "#4DA3FF"})
		}
		for i, f := range faces {
			face, err := rs.Rasterize(pr.Face(f, 120), 1)
			if err != nil {
				t.Fatal(err)
			}
			x := gap + (i%cols)*(key+gap)
			y := gap + pi*(rowsPer*(key+gap)+gap) + (i/cols)*(key+gap)
			draw.Draw(img, image.Rect(x, y, x+key, y+key), face, image.Point{}, draw.Over)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("testdata", "icons", "sheet.png"), b.Bytes(), 0o666); err != nil {
		t.Fatal(err)
	}
}
