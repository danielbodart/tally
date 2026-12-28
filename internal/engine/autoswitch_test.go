package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/provider"
)

var autoConfig = strings.Replace(headsetConfig, `"headset": {"role": "output"}`,
	`"headset": {"role": "output", "pauseMedia": true, "autoSwitch": {"on": ["switch", "Arctis"], "off": ["switch", "Speakers"]}}`, 1)

// newAutoRig starts with the setup, and the dongle with the headset in
// the first state. The switch commands change the setup, as
// audio-switch does, but fire no trigger: the engine must run the
// statuses itself.
func newAutoRig(t *testing.T, cfg, setup string, first provider.HeadsetState) (*rig, *audio, *fakePlayer) {
	t.Helper()
	if cfg == headsetConfig {
		t.Fatal("the config has no autoSwitch")
	}
	a := &audio{setup: setup}
	answers := a.answers()
	for _, s := range []string{"Arctis", "Speakers"} {
		answers["switch "+s] = func([]string) provider.Result {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.setup = s
			return provider.Result{}
		}
	}
	p := &fakePlayer{bus: spotify, status: "Playing"}
	g := newRig(t, cfg, answers, func(d *Deps) { d.Mute = a; d.Player = p })
	g.e.Start()
	g.settle()
	g.headset(first)
	return g, a, p
}

func (g *rig) switches() []string {
	var out []string
	for _, c := range g.r.took() {
		if strings.HasPrefix(c, "switch ") {
			out = append(out, c)
		}
	}
	return out
}

func wantSwitches(t *testing.T, g *rig, want ...string) {
	t.Helper()
	if got := g.switches(); !slices.Equal(got, want) {
		t.Errorf("switches %q, want %q", got, want)
	}
}

func TestPowerOnAndOffSwitchTheSetup(t *testing.T) {
	g, _, _ := newAutoRig(t, autoConfig, "Speakers", headsetOff)
	wantSwitches(t, g)
	g.headset(on(provider.MicLive))
	wantSwitches(t, g, "switch Arctis")
	if f := g.face(2); f.Sub != "Active" {
		t.Errorf("on: the headset key is %+v", f)
	}
	if f := g.face(1); f.Sub != "Ready" {
		t.Errorf("on: the speakers key is %+v", f)
	}
	g.headset(headsetOff)
	wantSwitches(t, g, "switch Arctis", "switch Speakers")
	if f := g.face(1); f.Sub != "Active" {
		t.Errorf("off: the speakers key is %+v", f)
	}
	want := []string{
		"headset: the dongle is there",
		"headset: the headset turned on; switch the setup: switch Arctis",
		"headset: the headset turned off; switch the setup: switch Speakers",
	}
	if got := g.logs.all(); !slices.Equal(got, want) {
		t.Errorf("logs %q, want %q", got, want)
	}
}

// The switch wins over a setup that Dan chose by hand.
func TestOnSwitchesAfterAManualChoice(t *testing.T) {
	g, a, _ := newAutoRig(t, autoConfig, "Arctis", on(provider.MicLive))
	g.switchTo(a, "Speakers")
	g.headset(headsetOff)
	g.headset(on(provider.MicLive))
	wantSwitches(t, g, "switch Speakers", "switch Arctis")
}

func TestBluetoothDoesNotSwitch(t *testing.T) {
	g, _, p := newAutoRig(t, autoConfig, "Arctis", on(provider.MicLive))
	g.headset(bluetooth())
	g.headset(on(provider.MicLive))
	wantSwitches(t, g)
	// The Bluetooth pause stays as it was.
	wantCalls(t, p, "pause "+spotify, "play "+spotify)
}

// The first state at the start, and the state when the dongle comes,
// are no turn on or off.
func TestTheStartAndTheDongleDoNotSwitch(t *testing.T) {
	g, _, _ := newAutoRig(t, autoConfig, "Speakers", on(provider.MicLive))
	g.headset(provider.HeadsetState{Battery: -1}) // unplugged
	g.headset(on(provider.MicLive))               // plugged in, the headset on
	g.headset(provider.HeadsetState{Battery: -1})
	g.headset(headsetOff)
	wantSwitches(t, g)
	g, _, _ = newAutoRig(t, autoConfig, "Arctis", headsetOff)
	wantSwitches(t, g)
}

// The power of the headset does not pause or play: it only switches.
func TestPowerSwitchesDoNotPauseOrPlay(t *testing.T) {
	g, _, p := newAutoRig(t, autoConfig, "Arctis", on(provider.MicLive))
	g.headset(headsetOff)
	g.headset(on(provider.MicLive))
	wantSwitches(t, g, "switch Speakers", "switch Arctis")
	wantCalls(t, p)
}

func TestOnlyOff(t *testing.T) {
	cfg := strings.Replace(autoConfig, `"on": ["switch", "Arctis"], `, "", 1)
	g, _, _ := newAutoRig(t, cfg, "Arctis", on(provider.MicLive))
	g.headset(headsetOff)
	g.headset(on(provider.MicLive))
	wantSwitches(t, g, "switch Speakers")
}

func TestAFailedSwitchWarns(t *testing.T) {
	cfg := strings.Replace(autoConfig, `"off": ["switch", "Speakers"]`, `"off": ["broken"]`, 1)
	g, _, _ := newAutoRig(t, cfg, "Arctis", on(provider.MicLive))
	g.headset(headsetOff)
	if k, _ := g.s.key(2); !k.Face.Warn {
		t.Errorf("the headset key does not warn: %+v", k.Face)
	}
	if got := g.logs.all(); !slices.Contains(got, "headset: the switch: broken exited 127: not found") {
		t.Errorf("logs %q", got)
	}
}
