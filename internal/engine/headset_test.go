package engine

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	audiomod "github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/view"
)

// headsetConfig is Dan's top row: the mic, the speakers, the headset;
// and the mic dial. The "headset" section names the output key and the
// mic slots.
const headsetConfig = `{"keys": [
	{"id": "mic", "icon": "mic", "label": "Mic", "press": ["mic", "toggle"], "status": ["mic", "status"],
	 "states": {"live": {"sub": "Live", "tone": "live"}, "muted": {"icon": "mic-off", "sub": "Muted", "tone": "alert"}},
	 "refresh": ["audio"]},
	{"icon": "speaker", "label": "Speakers", "press": ["switch", "Speakers"], "status": ["setup"],
	 "states": {"Speakers live": {"sub": "Active", "tone": "active"}, "default": {"sub": "Ready"}}, "refresh": ["audio"]},
	{"id": "headset", "icon": "headset", "label": "Headset", "press": ["switch", "Arctis"], "status": ["setup"],
	 "states": {"Arctis live": {"sub": "Active", "tone": "active"},
	            "Arctis muted": {"icon": "headset-off", "sub": "Muted", "tone": "alert"}, "default": {"sub": "Ready"}},
	 "refresh": ["audio"]}],
	"dials": [{"id": "mic-dial", "press": ["mic", "toggle"], "status": ["mic", "status"],
	           "panel": {"kind": "level", "label": "Mic"}}],
	"headset": {"output": "headset", "mic": ["mic", "mic-dial"]}}`

// audio is the fake sound server: the setup, and the software mute of
// the default input, which the mic commands and the audio module's mute
// share. The test tells the recording and the inputs; the module gets
// them at once, on the test's goroutine, so a settle after sees them.
type audio struct {
	mu     sync.Mutex
	setup  string
	muted  bool
	sets   []bool
	rec    func(audiomod.Recording)
	inputs func(audiomod.Inputs)
}

func (a *audio) Changes(context.Context, func()) {}

func (a *audio) Recording(_ context.Context, tell func(audiomod.Recording)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rec = tell
}

func (a *audio) Inputs(_ context.Context, tell func(audiomod.Inputs)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.inputs = tell
}

func (a *audio) SetInputMute(_ context.Context, muted bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.muted = muted
	a.sets = append(a.sets, muted)
	return nil
}

// tellRecording tells the module a recording state, if it follows it.
func (a *audio) tellRecording(r audiomod.Recording) {
	a.mu.Lock()
	tell := a.rec
	a.mu.Unlock()
	if tell != nil {
		tell(r)
	}
}

// tellInputs tells the module the inputs, if it follows them.
func (a *audio) tellInputs(in audiomod.Inputs) {
	a.mu.Lock()
	tell := a.inputs
	a.mu.Unlock()
	if tell != nil {
		tell(in)
	}
}

func (a *audio) mutes() []bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]bool(nil), a.sets...)
}

func (a *audio) answers() map[string]func([]string) command.Output {
	status := func() command.Output {
		if a.muted {
			return command.Output{Stdout: "muted\nlevel=40\n"}
		}
		return command.Output{Stdout: "live\nlevel=40\n"}
	}
	return map[string]func([]string) command.Output{
		"setup": func([]string) command.Output {
			a.mu.Lock()
			defer a.mu.Unlock()
			return command.Output{Stdout: a.setup + " live\n"}
		},
		"mic status": func([]string) command.Output {
			a.mu.Lock()
			defer a.mu.Unlock()
			return status()
		},
		"mic toggle": func([]string) command.Output {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.muted = !a.muted
			return status()
		},
	}
}

func newHeadsetRig(t *testing.T, setup string) (*rig, *audio) {
	t.Helper()
	a := &audio{setup: setup}
	g := newRig(t, headsetConfig, a.answers(), func(d *rigSetup) { d.Audio = a })
	g.e.Start()
	g.settle()
	return g, a
}

func (g *rig) headset(s headset.State) {
	g.dongle.Set(s)
	g.settle()
}

// switchTo changes the active setup, as audio-switch does, and fires
// the audio trigger.
func (g *rig) switchTo(a *audio, setup string) {
	a.mu.Lock()
	a.setup = setup
	a.mu.Unlock()
	g.t.fire("audio")
	g.settle()
}

func on(mic headset.MicSwitch) headset.State {
	return headset.State{Present: true, Connected: true, Battery: 66, Charge: headset.ChargeBattery, Mic: mic, ModeKnown: true}
}

func TestTheHeadsetSwitchMutesAndUnmutesTheInput(t *testing.T) {
	g, a := newHeadsetRig(t, "Arctis")
	g.headset(on(headset.MicLive))
	if m := a.mutes(); len(m) != 0 {
		t.Fatalf("a live switch at the start changed the mute: %v", m)
	}
	g.headset(on(headset.MicMuted))
	f := g.face(0)
	if f.Sub != "Headset" || f.Tone != "alert" || f.Badge != view.BadgeHeadset {
		t.Errorf("muted on the headset: the mic key is %+v", f)
	}
	if !a.muted {
		t.Error("the headset switch did not mute the input")
	}
	g.headset(on(headset.MicLive))
	if a.muted {
		t.Error("the headset switch did not unmute the input")
	}
	if f := g.face(0); f.Sub != "Live" || f.Badge != view.BadgeNone {
		t.Errorf("live again: the mic key is %+v", f)
	}
	if m := a.mutes(); !slices.Equal(m, []bool{true, false}) {
		t.Errorf("the mutes were %v, want [true false]", m)
	}
}

func TestTheHeadsetUnmutesAMuteFromTheDeck(t *testing.T) {
	g, a := newHeadsetRig(t, "Arctis")
	g.headset(on(headset.MicLive))
	g.keyDown(0) // the deck mutes
	if !a.muted {
		t.Fatal("the mic key did not mute")
	}
	g.headset(on(headset.MicMuted))
	g.headset(on(headset.MicLive))
	if a.muted {
		t.Error("one push on the headset did not make the mic live")
	}
}

func TestAPressCannotUnmuteTheHeadsetSwitch(t *testing.T) {
	g, a := newHeadsetRig(t, "Arctis")
	g.headset(on(headset.MicMuted))
	g.keyDown(0)
	g.feed(input.Event{Kind: input.StripTap, Index: 0})
	if n := g.calls("mic toggle"); n != 0 {
		t.Errorf("a press while the switch mutes ran the toggle %d times", n)
	}
	if !a.muted {
		t.Error("a press unmuted the input")
	}
	f := g.face(0)
	if !f.Warn || f.Reason != "Press on headset" || f.Label != "Mic" || f.Icon == nil || *f.Icon != *config.BuiltinIcon("headset") {
		t.Errorf("the flash is %+v", f)
	}
	g.advance(WarnFor * time.Millisecond)
	if f := g.face(0); f.Sub != "Headset" {
		t.Errorf("after the flash the mic key is %+v", f)
	}
}

func TestTheSpeakersSetupIgnoresTheHeadset(t *testing.T) {
	g, a := newHeadsetRig(t, "Speakers")
	g.headset(on(headset.MicMuted))
	g.headset(on(headset.MicLive))
	g.headset(on(headset.MicMuted))
	if m := a.mutes(); len(m) != 0 {
		t.Errorf("with the speakers the switch changed the mute: %v", m)
	}
	if f := g.face(0); f.Sub != "Live" || f.Badge != view.BadgeNone {
		t.Errorf("with the speakers the mic key is %+v", f)
	}
	g.keyDown(0)
	if g.calls("mic toggle") != 1 || !a.muted {
		t.Error("with the speakers the mic key did not toggle")
	}
}

func TestAMutedSwitchMutesWhenTheHeadsetBecomesActive(t *testing.T) {
	g, a := newHeadsetRig(t, "Speakers")
	g.headset(on(headset.MicMuted))
	g.switchTo(a, "Arctis")
	if m := a.mutes(); !slices.Equal(m, []bool{true}) {
		t.Errorf("the mutes were %v, want [true]", m)
	}
}

func TestAHeadsetThatComesOnLiveDoesNotUnmute(t *testing.T) {
	g, a := newHeadsetRig(t, "Arctis")
	g.keyDown(0) // the deck mutes
	g.headset(headset.State{Present: true, Battery: -1})
	if f := g.face(0); f.Sub != "No mic" || f.Tone != "dim" {
		t.Errorf("with the headset off the mic key is %+v", f)
	}
	g.headset(on(headset.MicLive))
	if !a.muted {
		t.Error("a headset that came on live unmuted the input")
	}
}

func TestTheOutputKeyShowsTheHeadset(t *testing.T) {
	g, _ := newHeadsetRig(t, "Arctis")
	if f := g.face(2); f.Badge != view.BadgeNone || f.Sub != "Active" {
		t.Errorf("without the dongle the key is %+v", f)
	}
	g.headset(on(headset.MicLive))
	f := g.face(2)
	if f.Badge != view.BadgeBattery || f.Battery != (view.Battery{Percent: 66}) || f.Tone != "active" {
		t.Errorf("connected: the key is %+v", f)
	}
	s := on(headset.MicLive)
	s.Battery = 10
	g.headset(s)
	if f := g.face(2); f.Battery.Level != view.BatteryCritical {
		t.Errorf("at 10%%: the key is %+v", f)
	}
	s.Bluetooth = true
	g.headset(s)
	if f := g.face(2); f.Tone != "bluetooth" || f.Sub != "Bluetooth" || f.Badge != view.BadgeBluetooth {
		t.Errorf("Bluetooth: the key is %+v", f)
	}
	g.headset(headset.State{Present: true, Battery: -1})
	if f := g.face(2); f.Tone != "dim" || f.Sub != "Off" {
		t.Errorf("off: the key is %+v", f)
	}
}

// With the headset off, a press of the output key does not switch: the
// key shows HEADSET OFF for 1.5 s. In Bluetooth mode it shows BLUETOOTH
// MODE. With no data from the dongle, the press switches as before.
func TestTheOutputKeyRefusesAHeadsetThatCannotPlay(t *testing.T) {
	g, _ := newHeadsetRig(t, "Speakers")
	g.headset(headset.State{Present: true, Battery: -1})
	g.keyDown(2)
	if n := g.calls("switch Arctis"); n != 0 {
		t.Errorf("a press with the headset off switched %d times", n)
	}
	f := g.face(2)
	if !f.Warn || f.Reason != "Headset off" || f.Label == "" || f.Icon == nil || *f.Icon != *config.BuiltinIcon("headset-off") {
		t.Errorf("the hint is %+v", f)
	}
	g.advance(WarnFor * time.Millisecond)
	if f := g.face(2); f.Warn || f.Sub != "Off" {
		t.Errorf("after the hint %+v", f)
	}

	bt := on(headset.MicLive)
	bt.Bluetooth = true
	g.headset(bt)
	g.keyDown(2)
	if n := g.calls("switch Arctis"); n != 0 {
		t.Errorf("a press in Bluetooth mode switched %d times", n)
	}
	if f := g.face(2); !f.Warn || f.Reason != "Bluetooth" || f.Badge != view.BadgeBluetooth {
		t.Errorf("the hint is %+v", f)
	}
	g.advance(WarnFor * time.Millisecond)

	g.headset(on(headset.MicLive))
	g.keyDown(2)
	if n := g.calls("switch Arctis"); n != 1 {
		t.Errorf("a press with the headset on switched %d times", n)
	}
	// The dongle is gone: no data, so the press switches.
	g.headset(headset.State{Battery: -1})
	g.keyDown(2)
	if n := g.calls("switch Arctis"); n != 2 {
		t.Errorf("a press with no dongle switched %d times", n-1)
	}
}

// Without a sound server, the audio module gives no mute actions: the
// headset switch logs that it cannot mute, and the mic key does not
// show a failure.
func TestTheHeadsetSwitchWithNoSoundServer(t *testing.T) {
	a := &audio{setup: "Arctis"}
	g := newRig(t, headsetConfig, a.answers())
	g.e.Start()
	g.settle()
	g.headset(on(headset.MicLive))
	g.headset(on(headset.MicMuted))
	const want = "; cannot mute the default input on this system"
	var n int
	for _, l := range g.logs.all() {
		if len(l) > len(want) && l[len(l)-len(want):] == want {
			n++
		}
	}
	if n != 1 {
		t.Errorf("logs %q, want one line that ends %q", g.logs.all(), want)
	}
	if f := g.face(0); f.Warn || f.Sub != "Headset" {
		t.Errorf("the mic key is %+v", f)
	}
	if m := a.mutes(); len(m) != 0 {
		t.Errorf("mutes %v", m)
	}
}
