package theme

import (
	"math"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/look/svgicon"
)

type configCase struct {
	Error string `json:"error"`
}

func messages(t *testing.T) []string {
	var cases []configCase
	golden.JSON(t, "config/cases.json", &cases)
	var out []string
	for _, c := range cases {
		out = append(out, c.Error)
	}
	return out
}

func contains(all []string, want string) bool {
	for _, m := range all {
		if strings.Contains(m, want) {
			return true
		}
	}
	return false
}

func TestNamesAreInTheOrderOfTheTSMessages(t *testing.T) {
	all := messages(t)
	if want := "known: " + strings.Join(ToneNames(), ", "); !contains(all, want) {
		t.Errorf("no TS message has %q", want)
	}
	// The icons of the TS tally come first, in its order.
	if want := "known: " + strings.Join(IconNames()[:tsIcons], ", "); !contains(all, want) {
		t.Errorf("no TS message has %q", want)
	}
}

// tsIcons is the number of icons of the TS tally.
const tsIcons = 13

func TestEveryIconPathIsInTheTSFaces(t *testing.T) {
	for _, name := range IconNames()[:tsIcons] {
		i, ok := IconOf(name)
		if !ok {
			t.Fatalf("no icon %s", name)
		}
		svg := golden.SVG(t, "keys/tone-idle-"+name)
		if !strings.Contains(svg, `d="`+i.D+`"`) {
			t.Errorf("%s: path not in the TS face", name)
		}
		if i.Solid != "" && !strings.Contains(svg, `d="`+i.Solid+`"`) {
			t.Errorf("%s: solid path not in the TS face", name)
		}
	}
}

func TestEveryToneColourIsInTheTSFaces(t *testing.T) {
	for _, name := range ToneNames() {
		tone, _ := Original().Colors.Tone(name)
		if name == RunningTone {
			name = "pending" // its name in the TS tally
		}
		svg := golden.SVG(t, "keys/tone-"+name+"-speaker")
		for _, c := range []string{tone.BG, tone.Icon, tone.Label, tone.Sub} {
			if !strings.Contains(svg, c) {
				t.Errorf("%s: %s not in the TS face", name, c)
			}
		}
	}
}

// Each icon after the TS ones comes from its file in icons/, and each
// file is an icon: no file is extra.
func TestTheIconFiles(t *testing.T) {
	files, err := iconFiles.ReadDir("icons")
	if err != nil {
		t.Fatal(err)
	}
	names := IconNames()[tsIcons:]
	if len(files) != len(names) {
		t.Errorf("%d files for %d icons", len(files), len(names))
	}
	for _, name := range names {
		i, ok := IconOf(name)
		if !ok || i.D == "" && i.Solid == "" {
			t.Errorf("%s: no paths", name)
		}
		data, _ := iconFiles.ReadFile("icons/" + name + ".svg")
		if !strings.Contains(string(data), "<!-- "+name+": ") {
			t.Errorf("%s: the file has no licence comment", name)
		}
	}
	// A logo has the margin around the viewBox of its file. The grid is
	// square, with the centre of the file. A line icon has the 24-unit grid.
	for name := range logos {
		data, _ := iconFiles.ReadFile("icons/" + name + ".svg")
		p, err := svgicon.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		vb := p.ViewBox
		if vb == ([4]float64{}) {
			vb = [4]float64{0, 0, 24, 24}
		}
		side := max(vb[2], vb[3]) * LogoMargin
		want := [4]float64{vb[0] + vb[2]/2 - side/2, vb[1] + vb[3]/2 - side/2, side, side}
		i, _ := IconOf(name)
		for k := range want {
			if math.Abs(i.ViewBox[k]-want[k]) > 1e-9 {
				t.Errorf("%s: grid %v, want %v", name, i.ViewBox, want)
				break
			}
		}
	}
	// The files of these logos have a viewBox tightened about its centre
	// for optical balance. The grid is the one of the source artwork at
	// the given size.
	for name, c := range map[string]struct {
		art  [4]float64
		size float64
	}{
		"sky":         {[4]float64{0, 0, 24, 24}, 1.2},
		"playstation": {[4]float64{0, 0, 24, 24}, 1.2},
		"dvd":         {[4]float64{0, 0, 1058.4, 465.84}, 1.3},
	} {
		want := Grow(c.art, LogoMargin/c.size)
		i, _ := IconOf(name)
		for k := range want {
			if math.Abs(i.ViewBox[k]-want[k]) > 1e-3 {
				t.Errorf("%s: grid %v, want %v", name, i.ViewBox, want)
				break
			}
		}
	}
	if i, _ := IconOf("home"); i.ViewBox != ([4]float64{}) {
		t.Errorf("home: %v", i.ViewBox)
	}
}
