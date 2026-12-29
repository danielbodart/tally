package engine

import (
	"strings"
	"testing"

	audiomod "github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/view"
)

// recordingConfig is headsetConfig with the mic key in the "recording"
// of the audio section.
var recordingConfig = `{"audio": {"recording": ["mic"]}, ` + strings.TrimPrefix(
	strings.Replace(headsetConfig, `"headset": {"role": "mic"}},`, `"headset": {"role": "mic"}, "id": "mic"},`, 1), "{")

func (g *rig) recording(r audiomod.Recording) {
	g.sound.tellRecording(r)
	g.settle()
}

func TestTheMicKeyShowsTheProgramThatRecords(t *testing.T) {
	if recordingConfig == headsetConfig {
		t.Fatal("the config has no recording")
	}
	a := &audio{setup: "Arctis"}
	g := newRig(t, recordingConfig, a.answers(), func(d *rigSetup) { d.Audio = a })
	g.e.Start()
	g.settle()
	g.headset(on(headset.MicLive))
	if f := g.face(0); f.Tone != "idle" || f.Sub != "Ready" {
		t.Errorf("nothing records: %+v", f)
	}
	g.recording(audiomod.Recording{On: true, App: "Firefox"})
	if f := g.face(0); f.Tone != "active" || f.Sub != "Firefox" || f.SubFallback != "Live" {
		t.Errorf("Firefox records: %+v", f)
	}
	// A mute from the deck shows MUTED, with no name.
	g.keyDown(0)
	if f := g.face(0); f.Tone != "alert" || f.Sub != "Muted" {
		t.Errorf("muted on the deck: %+v", f)
	}
	g.keyDown(0)
	// The headset switch wins over the program.
	g.headset(on(headset.MicMuted))
	if f := g.face(0); f.Sub != "Headset" || f.Badge != view.BadgeHeadset {
		t.Errorf("muted on the headset: %+v", f)
	}
	g.headset(on(headset.MicLive))
	bt := on(headset.MicLive)
	bt.Bluetooth = true
	g.headset(bt)
	if f := g.face(0); f.Tone != "bluetooth" || f.Sub != "Bluetooth" || f.Badge != view.BadgeBluetooth {
		t.Errorf("Bluetooth: %+v", f)
	}
	g.headset(on(headset.MicLive))
	g.recording(audiomod.Recording{})
	if f := g.face(0); f.Sub != "Ready" {
		t.Errorf("the program stopped: %+v", f)
	}
	// The other keys do not change.
	if f := g.face(1); f.Sub != "Ready" {
		t.Errorf("the speakers key is %+v", f)
	}
}

func TestAKeyWithoutRecordingIgnoresIt(t *testing.T) {
	g, _ := newHeadsetRig(t, "Arctis")
	g.recording(audiomod.Recording{On: true, App: "Firefox"})
	if f := g.face(0); f.Tone != "live" || f.Sub != "Live" {
		t.Errorf("the mic key is %+v", f)
	}
}

// The program shows only when the key's face is its "live" state: a key
// with no "live" state shows its default for "live", with no program.
func TestRecordingFollowsTheSelectedState(t *testing.T) {
	cfg := strings.Replace(recordingConfig, `"live": {"sub": "Live", "tone": "live"}, `, `"default": {"sub": "On"}, `, 1)
	if cfg == recordingConfig {
		t.Fatal("the config still has a live state")
	}
	a := &audio{setup: "Arctis"}
	g := newRig(t, cfg, a.answers(), func(d *rigSetup) { d.Audio = a })
	g.e.Start()
	g.settle()
	g.recording(audiomod.Recording{On: true, App: "Firefox"})
	if f := g.face(0); f.Sub != "On" {
		t.Errorf("the key is %+v", f)
	}
}
