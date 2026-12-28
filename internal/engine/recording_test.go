package engine

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

// recordingConfig is headsetConfig with "recording" on the mic key.
var recordingConfig = strings.Replace(headsetConfig, `"headset": {"role": "mic"}},`, `"headset": {"role": "mic"}, "recording": true},`, 1)

func (g *rig) recording(r provider.Recording) {
	g.e.Recording(r)
	g.settle()
}

func TestTheMicKeyShowsTheProgramThatRecords(t *testing.T) {
	if recordingConfig == headsetConfig {
		t.Fatal("the config has no recording")
	}
	a := &audio{setup: "Arctis"}
	g := newRig(t, recordingConfig, a.answers(), func(d *Deps) { d.Mute = a })
	g.e.Start()
	g.settle()
	g.headset(on(provider.MicLive))
	if f := g.face(0); f.Tone != "idle" || f.Sub != "Ready" {
		t.Errorf("nothing records: %+v", f)
	}
	g.recording(provider.Recording{On: true, App: "Firefox"})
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
	g.headset(on(provider.MicMuted))
	if f := g.face(0); f.Sub != "Headset" || f.Badge != view.BadgeHeadset {
		t.Errorf("muted on the headset: %+v", f)
	}
	g.headset(on(provider.MicLive))
	bt := on(provider.MicLive)
	bt.Bluetooth = true
	g.headset(bt)
	if f := g.face(0); f.Tone != "bluetooth" || f.Sub != "Bluetooth" || f.Badge != view.BadgeBluetooth {
		t.Errorf("Bluetooth: %+v", f)
	}
	g.headset(on(provider.MicLive))
	g.recording(provider.Recording{})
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
	g.recording(provider.Recording{On: true, App: "Firefox"})
	if f := g.face(0); f.Tone != "live" || f.Sub != "Live" {
		t.Errorf("the mic key is %+v", f)
	}
}
