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
	if want := "known: " + strings.Join(IconNames(), ", "); !contains(all, want) {
		t.Errorf("no TS message has %q", want)
	}
}

func TestEveryIconPathIsInTheTSFaces(t *testing.T) {
	for _, name := range IconNames() {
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
