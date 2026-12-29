package engine

import (
	"slices"
	"strings"
	"testing"

	audiomod "github.com/danielbodart/tally/internal/modules/audio"
)

// needsConfig is headsetConfig with a mic key that shows the programs
// that record, and needs the raw Vocaster node while the virtual host
// mic is the default input.
var needsConfig = `{"audio": {"recording": ["mic"], "needs": {"mic": {"vmic": "raw"}}}, ` + strings.TrimPrefix(
	strings.Replace(headsetConfig, `"headset": {"role": "mic"}},`, `"headset": {"role": "mic"}, "id": "mic"},`, 1), "{")

func (g *rig) inputs(def string, names ...string) {
	g.sound.tellInputs(audiomod.Inputs{Known: true, Default: def, Names: names})
	g.settle()
}

func TestAMissingInputShowsNoMic(t *testing.T) {
	if needsConfig == headsetConfig {
		t.Fatal("the config has no needs")
	}
	g, _ := newNeedsRig(t, needsConfig, "Speakers")
	g.recording(audiomod.Recording{On: true, App: "Firefox"})
	// Not known yet: the status shows.
	if f := g.face(0); f.Sub != "Firefox" {
		t.Errorf("not known: %+v", f)
	}
	g.inputs("vmic", "vmic", "raw")
	if f := g.face(0); f.Sub != "Firefox" || f.Tone != "active" {
		t.Errorf("there: %+v", f)
	}
	// The Vocaster goes off: the virtual input stays, the raw one goes.
	// A stream on the virtual input does not make it green.
	g.inputs("vmic", "vmic")
	if f := g.face(0); f.Sub != "No mic" || f.Tone != "dim" {
		t.Errorf("missing: %+v", f)
	}
	g.inputs("vmic", "vmic", "raw")
	if f := g.face(0); f.Sub != "Firefox" {
		t.Errorf("back: %+v", f)
	}
	// Another default input needs nothing.
	g.inputs("headset-mic", "vmic", "headset-mic")
	if f := g.face(0); f.Sub != "Firefox" {
		t.Errorf("another default: %+v", f)
	}
	// The server goes: not known, so the status shows.
	g.inputs("vmic", "vmic")
	g.sound.tellInputs(audiomod.Inputs{})
	g.settle()
	if f := g.face(0); f.Sub != "Firefox" {
		t.Errorf("no server: %+v", f)
	}
	want := []string{
		"mic: the input raw is not there; the key shows NO MIC",
		"mic: no input is missing; the key shows its status",
		"mic: the input raw is not there; the key shows NO MIC",
		"mic: no input is missing; the key shows its status",
	}
	if got := g.logs.all(); !slices.Equal(got, want) {
		t.Errorf("logs %q, want %q", got, want)
	}
}

// "needs" changes only its own key: the Speakers key stays as it was.
func TestNeedsLeavesTheOtherKeys(t *testing.T) {
	g, _ := newNeedsRig(t, needsConfig, "Speakers")
	before := g.face(1)
	g.inputs("vmic", "vmic")
	if f := g.face(1); f != before {
		t.Errorf("the speakers key changed: %+v, was %+v", f, before)
	}
}

func newNeedsRig(t *testing.T, cfg, setup string) (*rig, *audio) {
	t.Helper()
	a := &audio{setup: setup}
	g := newRig(t, cfg, a.answers(), func(d *rigSetup) { d.Audio = a })
	g.e.Start()
	g.settle()
	return g, a
}
