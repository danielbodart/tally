package theme

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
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
		tone, _ := ToneOf(name)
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
	// A logo has the margin; a line icon has the 24-unit grid.
	if i, _ := IconOf("sky"); i.ViewBox != [4]float64{-2, -2, 28, 28} {
		t.Errorf("sky: %v", i.ViewBox)
	}
	if i, _ := IconOf("home"); i.ViewBox != ([4]float64{}) {
		t.Errorf("home: %v", i.ViewBox)
	}
}
