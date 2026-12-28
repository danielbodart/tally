package render

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/render/raster"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The faces of the headset keys. They came after the TS, so their
// golden files are Go's own: testdata/headset/<name>.svg, drawn with
// theme.Defaults() and the real font widths. To record them again after
// a planned change, run the test with TALLY_UPDATE_GOLDEN=1 and look at
// the result with `tally render`.

func headsetFaces() []struct {
	name string
	face view.Face
} {
	hs, off := icon("headset"), icon("headset-off")
	bat := func(pct int, charging bool, level view.BatteryLevel) view.Battery {
		return view.Battery{Percent: pct, Charging: charging, Level: level}
	}
	face := func(tone, sub string, ic *theme.Icon, badge view.BadgeKind, b view.Battery) view.Face {
		return view.Face{Icon: ic, Label: "Headset", Sub: sub, Tone: tone, Badge: badge, Battery: b}
	}
	return []struct {
		name string
		face view.Face
	}{
		{"active", face("active", "Active", hs, view.BadgeBattery, bat(66, false, view.BatteryOK))},
		{"ready", face("idle", "Ready", hs, view.BadgeBattery, bat(66, false, view.BatteryOK))},
		{"charging", face("active", "Active", hs, view.BadgeBattery, bat(66, true, view.BatteryOK))},
		{"low", face("active", "Active", hs, view.BadgeBattery, bat(25, false, view.BatteryLow))},
		{"critical", face("active", "Active", hs, view.BadgeBattery, bat(12, false, view.BatteryCritical))},
		{"critical-charging", face("active", "Active", hs, view.BadgeBattery, bat(8, true, view.BatteryCritical))},
		{"muted", face("alert", "Muted", off, view.BadgeBattery, bat(66, false, view.BatteryOK))},
		{"full", face("active", "", hs, view.BadgeBattery, bat(100, false, view.BatteryOK))},
		{"off", face("dim", "Off", off, view.BadgeNone, view.Battery{})},
		{"bluetooth", face("bluetooth", "Bluetooth", hs, view.BadgeBluetooth, view.Battery{})},
		{"bluetooth-idle", face("bluetooth-idle", "Bluetooth", hs, view.BadgeBluetooth, view.Battery{})},
		{"mic-headset", view.Face{Icon: icon("mic-off"), Label: "Mic", Sub: "Headset", Tone: "alert", Badge: view.BadgeHeadset}},
		{"mic-no-mic", view.Face{Icon: icon("mic-off"), Label: "Mic", Sub: "No mic", Tone: "dim"}},
		{"mic-bluetooth", view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Bluetooth", Tone: "bluetooth", Badge: view.BadgeBluetooth}},
		{"mic-recording", view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Firefox", SubFallback: "Live", Tone: "active"}},
		{"mic-recording-long", view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Microsoft Teams (Preview)", SubFallback: "Live", Tone: "active"}},
		{"mic-ready", view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Ready", Tone: "idle"}},
		{"mic-muted", view.Face{Icon: icon("mic-off"), Label: "Mic", Sub: "Muted", Tone: "alert"}},
		{"press-on-headset", view.Face{Icon: hs, Label: "Mic", Tone: "idle", Warn: true, Reason: "Press on headset"}},
		{"hint-headset-off", view.Face{Icon: off, Label: "Headset", Tone: "active", Warn: true, Reason: "Headset off"}},
		{"hint-bluetooth-mode", view.Face{Icon: hs, Label: "Headset", Tone: "active", Warn: true, Reason: "Bluetooth", Badge: view.BadgeBluetooth}},
		{"failed-with-badge", view.Face{Icon: hs, Label: "Headset", Sub: "Active", Tone: "active", Badge: view.BadgeBattery,
			Battery: bat(66, false, view.BatteryOK), Warn: true}},
	}
}

func TestHeadsetFacesAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	update := os.Getenv("TALLY_UPDATE_GOLDEN") != ""
	for _, c := range headsetFaces() {
		got := r.Face(c.face, 120)
		path := filepath.Join("testdata", "headset", c.name+".svg")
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
}

// The badge and the rest of the face do not touch: no pixel of the
// badge is within 2 px of a pixel of the rest.
func TestTheBadgeDoesNotTouchTheIcon(t *testing.T) {
	r := Renderer{M: measurer(t)}
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range headsetFaces() {
		if c.face.Badge == view.BadgeNone || c.face.Warn {
			continue
		}
		tone, _ := theme.FaceToneOf(c.face.Tone)
		full := r.Face(c.face, 120)
		badge := badgeSVG(c.face, tone, theme.Colors{})
		if !strings.Contains(full, badge) {
			t.Fatalf("%s: no badge in the face", c.name)
		}
		rest, err := rs.Rasterize(strings.Replace(full, badge, "", 1), 1)
		if err != nil {
			t.Fatal(err)
		}
		alone, err := rs.Rasterize(svg("120", "120", `<rect width="120" height="120" fill="`+tone.BG+`"/>`+badge), 1)
		if err != nil {
			t.Fatal(err)
		}
		if overlapsBadge(alone, rest, hexRGB(tone.BG)) {
			t.Errorf("%s: the badge touches the icon", c.name)
		}
	}
}

// overlapsBadge tells if a pixel of the badge is within 2 px of a pixel
// of the icon.
func overlapsBadge(withBadge, iconOnly *image.NRGBA, bg [3]uint8) bool {
	isInk := func(img *image.NRGBA, x, y int) bool {
		c := img.NRGBAAt(x, y)
		return max(absDiff(c.R, bg[0]), absDiff(c.G, bg[1]), absDiff(c.B, bg[2])) > 40
	}
	for y := 2; y < 32; y++ {
		for x := 78; x < 118; x++ {
			if !isInk(withBadge, x, y) {
				continue
			}
			// A badge pixel: is there icon ink near it?
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					if isInk(iconOnly, x+dx, y+dy) {
						return true
					}
				}
			}
		}
	}
	return false
}

func TestPips(t *testing.T) {
	for pct, want := range map[int]int{0: 0, 1: 1, 12: 1, 25: 1, 26: 2, 50: 2, 66: 3, 75: 3, 76: 4, 100: 4, 120: 4, -5: 0} {
		if got := Pips(pct); got != want {
			t.Errorf("Pips(%d) = %d, want %d", pct, got, want)
		}
	}
}

// A face without the new fields is drawn as before: the TS goldens hold
// that. A battery face only adds to the SVG of the same face.
func TestTheStateLineHasThePercent(t *testing.T) {
	r := Renderer{M: measurer(t)}
	svg := r.Face(view.Face{Label: "Headset", Sub: "Active", Tone: "active", Badge: view.BadgeBattery, Battery: view.Battery{Percent: 66}}, 120)
	for _, want := range []string{">ACTIVE · </text>", ">66%</text>"} {
		if !strings.Contains(svg, want) {
			t.Errorf("no %q in %s", want, svg)
		}
	}
}

// A state word that is too wide shows the fallback. One that fits shows
// as it is, and the fallback changes nothing.
func TestTheSubFallback(t *testing.T) {
	r := Renderer{M: measurer(t)}
	face := func(sub, fallback string) view.Face {
		return view.Face{Icon: icon("mic"), Label: "Mic", Sub: sub, SubFallback: fallback, Tone: "active"}
	}
	if got, want := r.Face(face("Microsoft Teams (Preview)", "Live"), 120), r.Face(face("Live", ""), 120); got != want {
		t.Errorf("a long word with a fallback:\n%s", clip(got, want))
	}
	if got, want := r.Face(face("Chrome", "Live"), 120), r.Face(face("Chrome", ""), 120); got != want {
		t.Errorf("a word that fits:\n%s", clip(got, want))
	}
	if got := r.Face(face("Google Chrome", "Live"), 120); !strings.Contains(got, ">GOOGLE CHROME</text>") {
		t.Errorf("GOOGLE CHROME fits, but it is not there: %s", got)
	}
}
