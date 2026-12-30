package render

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The faces of the camera key and of a hold. Their golden files are
// Go's own, in testdata/camera, as for the headset faces.
func cameraFaces() []struct {
	name string
	face view.Face
} {
	cam, off := icon("camera"), icon("camera-off")
	face := func(tone, sub string, ic *theme.Icon) view.Face {
		return view.Face{Icon: ic, Label: "Camera", Sub: sub, Tone: tone}
	}
	hold := func(f view.Face, p float64, sub string) view.Face {
		f.Hold, f.Badge, f.Sub = p, view.BadgePower, sub
		if p >= 1 {
			f.Icon = icon("camera-off")
		}
		return f
	}
	ready, ftb := face("on", "Ready", cam), face("alert", "FTB", off)
	// fade is a face of a fade: idle, with the ring in a target tone.
	fade := func(ring string, ic *theme.Icon, p float64) view.Face {
		f := face("idle", "Fading", ic)
		f.Hold, f.RingTone = p, ring
		return f
	}
	speakers := view.Face{Icon: icon("speaker"), Label: "Speakers", Sub: "Ready", Tone: "idle"}
	return []struct {
		name string
		face view.Face
	}{
		{"off", face("dim", "Off", cam)},
		{"unknown", face("dim", "Unknown", cam)},
		{"starting", face("idle", "Starting", cam)},
		{"ready", ready},
		{"live", view.Face{Icon: cam, Label: "Camera", Sub: "Zoom", SubFallback: "Live", Tone: "active"}},
		{"ftb", ftb},
		{"ftb-idle-half", face("idle", "FTB", off)},
		{"ready-hold-30", hold(ready, 0.3, "Hold")},
		{"ready-hold-70", hold(ready, 0.7, "Off?")},
		{"ready-hold-100", hold(ready, 1, "Off")},
		{"live-hold-70", hold(view.Face{Icon: cam, Label: "Camera", Tone: "active"}, 0.7, "Off?")},
		{"ftb-hold-30", hold(ftb, 0.3, "Hold")},
		{"ftb-hold-70", hold(ftb, 0.7, "Off?")},
		{"ftb-hold-100", hold(ftb, 1, "Off")},
		{"dark-hold-30", func() view.Face { f := speakers; f.Hold = 0.3; return f }()},
		{"dark-hold-70", func() view.Face { f := speakers; f.Hold = 0.7; return f }()},
		{"dark-hold-100", func() view.Face { f := speakers; f.Hold = 1; return f }()},
		{"fading-ftb-0", fade("alert", off, 0.0001)},
		{"fading-ftb-30", fade("alert", off, 0.3)},
		{"fading-ftb-70", fade("alert", off, 0.7)},
		{"fading-ftb-100", fade("alert", off, 1)},
		{"fading-ready-30", fade("on", cam, 0.3)},
		{"fading-ready-70", fade("on", cam, 0.7)},
		{"fading-live-30", fade("active", cam, 0.3)},
		{"fading-live-70", fade("active", cam, 0.7)},
		{"starting-wait-30", func() view.Face {
			f := face("idle", "Starting", cam)
			f.Hold, f.RingTone = 0.3, theme.RunningTone
			return f
		}()},
		{"starting-wait-70", func() view.Face {
			f := face("idle", "Starting", cam)
			f.Hold, f.RingTone = 0.7, theme.RunningTone
			return f
		}()},
	}
}

func TestCameraFacesAreTheGoldens(t *testing.T) {
	r := Renderer{M: measurer(t)}
	update := os.Getenv("TALLY_UPDATE_GOLDEN") != ""
	for _, c := range cameraFaces() {
		got := r.Face(c.face, 120)
		path := filepath.Join("testdata", "camera", c.name+".svg")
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

// Every face of the camera key draws, ring and all.
func TestCameraFacesDraw(t *testing.T) {
	r := Renderer{M: measurer(t)}
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cameraFaces() {
		if _, err := rs.Rasterize(r.Face(c.face, 120), 1); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// The power badge does not touch the icon.
func TestThePowerBadgeDoesNotTouchTheIcon(t *testing.T) {
	r := Renderer{M: measurer(t)}
	rs, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, tone := range []string{"on", "active", "alert", "idle"} {
		f := view.Face{Icon: icon("camera"), Label: "Camera", Sub: "Hold", Tone: tone, Badge: view.BadgePower}
		tn, _ := theme.FaceToneOf(tone)
		full := r.Face(f, 120)
		badge := badgeSVG(f, tn, theme.Colors{})
		rest, err := rs.Rasterize(strings.Replace(full, badge, "", 1), 1)
		if err != nil {
			t.Fatal(err)
		}
		alone, err := rs.Rasterize(svg("120", "120", `<rect width="120" height="120" fill="`+tn.BG+`"/>`+badge), 1)
		if err != nil {
			t.Fatal(err)
		}
		if overlapsBadge(alone, rest, hexRGB(tn.BG)) {
			t.Errorf("%s: the badge touches the icon", tone)
		}
	}
}

// The ring starts at the top centre and goes clockwise: at a quarter it
// is at the middle of the right side, at a half at the bottom centre.
func TestRingPath(t *testing.T) {
	end := func(d string) (float64, float64) {
		i := strings.LastIndexAny(d, "LA")
		f := strings.Fields(strings.NewReplacer("L", " ", "A", " ", "Z", "").Replace(d[i:]))
		x, y := parseNum(t, f[len(f)-2]), parseNum(t, f[len(f)-1])
		return x, y
	}
	for _, c := range []struct {
		p    float64
		x, y float64
	}{{0.25, 117.5, 60}, {0.5, 60, 117.5}, {0.75, 2.5, 60}} {
		x, y := end(ringPath(c.p, 120, 120, 9.5, 2.5))
		if math.Abs(x-c.x) > 0.01 || math.Abs(y-c.y) > 0.01 {
			t.Errorf("at %v the ring ends at %v,%v, want %v,%v", c.p, x, y, c.x, c.y)
		}
	}
	if d := ringPath(1, 120, 120, 9.5, 2.5); !strings.HasSuffix(d, "Z") || !strings.HasPrefix(d, "M60 2.5") {
		t.Errorf("full ring %s", d)
	}
	if d := ringPath(0.5, 120, 120, 0, 2.5); strings.Contains(d, "A") {
		t.Errorf("square ring has arcs: %s", d)
	}
}

func parseNum(t *testing.T, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The ring is amber on a dark face, and the ink of the tone where amber
// does not read: white on red, dark on amber and green.
func TestRingColor(t *testing.T) {
	c := theme.Colors{}
	for tone, want := range map[string]string{"idle": theme.Amber, "dim": theme.Amber, "alert": "#FFFFFF", "on": "#1A1200", "active": "#07130B"} {
		tn, _ := theme.FaceToneOf(tone)
		if got := RingColor(tn, c.WarnColor()); got != want {
			t.Errorf("%s: %s, want %s", tone, got, want)
		}
	}
}
