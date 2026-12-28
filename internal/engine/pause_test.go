package engine

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
)

const spotify = "org.mpris.MediaPlayer2.spotify"

// fakePlayer is playerctld's active player.
type fakePlayer struct {
	mu     sync.Mutex
	bus    string
	status string
	calls  []string
}

func (p *fakePlayer) Active(context.Context) (string, string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bus, p.status, p.bus != "", nil
}

func (p *fakePlayer) Pause(_ context.Context, bus string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, "pause "+bus)
	p.status = "Paused"
	return nil
}

func (p *fakePlayer) Play(_ context.Context, bus string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, "play "+bus)
	p.status = "Playing"
	return nil
}

func (p *fakePlayer) set(bus, status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bus, p.status = bus, status
}

func (p *fakePlayer) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calls)
}

var pauseConfig = strings.Replace(headsetConfig, `"headset": {"role": "output"}`, `"headset": {"role": "output", "pauseMedia": true}`, 1)

func newPauseRig(t *testing.T, cfg, setup string) (*rig, *audio, *fakePlayer) {
	t.Helper()
	a := &audio{setup: setup}
	p := &fakePlayer{bus: spotify, status: "Playing"}
	g := newRig(t, cfg, a.answers(), func(d *Deps) { d.Mute = a; d.Player = p })
	g.e.Start()
	g.settle()
	g.headset(on(provider.MicLive))
	return g, a, p
}

func bluetooth() provider.HeadsetState {
	s := on(provider.MicLive)
	s.Bluetooth = true
	return s
}

var headsetOff = provider.HeadsetState{Present: true, Battery: -1}

// player fires the player trigger, as a change of the player does.
func (g *rig) player() {
	g.t.fire(config.TriggerPlayer)
	g.settle()
}

func wantCalls(t *testing.T, p *fakePlayer, want ...string) {
	t.Helper()
	if got := p.got(); !slices.Equal(got, want) {
		t.Errorf("player calls %q, want %q", got, want)
	}
}

func TestBluetoothPausesAndTheReturnPlays(t *testing.T) {
	if pauseConfig == headsetConfig {
		t.Fatal("the config has no pauseMedia")
	}
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	wantCalls(t, p, "pause "+spotify)
	// More states in Bluetooth mode pause nothing more.
	s := bluetooth()
	s.Battery = 60
	g.headset(s)
	g.player() // the pause itself
	wantCalls(t, p, "pause "+spotify)
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify, "play "+spotify)
	want := []string{
		"headset: the dongle is there",
		"headset: the headset went to Bluetooth mode; paused spotify",
		"headset: the headset is back; plays spotify again",
	}
	if got := g.logs.all(); !slices.Equal(got, want) {
		t.Errorf("logs %q, want %q", got, want)
	}
	// A second return plays nothing.
	g.headset(bluetooth())
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify, "play "+spotify, "pause "+spotify, "play "+spotify)
}

// The power of the headset does not pause or play.
func TestOffAndOnDoNotPauseOrPlay(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(headsetOff)
	g.headset(on(provider.MicLive))
	wantCalls(t, p)
}

// A headset that goes off in Bluetooth mode makes tally forget its
// pause: the return in dongle mode plays nothing.
func TestOffInBluetoothForgetsThePause(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	g.headset(headsetOff)
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify)
	if got := g.logs.all(); !slices.Contains(got, "headset: the headset is off; tally forgets its pause of spotify") {
		t.Errorf("logs %q", got)
	}
	// Back in Bluetooth mode and out of it, while it plays again: a new
	// pause and play.
	p.set(spotify, "Playing")
	g.headset(bluetooth())
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify, "pause "+spotify, "play "+spotify)
}

func TestNothingPlaysNothingPauses(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	p.set(spotify, "Paused")
	g.headset(bluetooth())
	g.headset(on(provider.MicLive))
	wantCalls(t, p)
	if got := g.logs.all(); !slices.Contains(got, "headset: the headset went to Bluetooth mode; nothing plays") {
		t.Errorf("logs %q", got)
	}
}

func TestAPlayInBetweenForgetsThePause(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	g.player() // the pause of tally
	p.set(spotify, "Playing")
	g.player() // the user plays
	p.set(spotify, "Paused")
	g.player() // and pauses again
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify)
}

func TestAnotherPlayerForgetsThePause(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	p.set("org.mpris.MediaPlayer2.firefox", "Paused")
	g.player()
	p.set(spotify, "Paused")
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify)
}

func TestAnotherPlayerAtTheReturnIsNotPlayed(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	// No player event: the check at the return sees the other player.
	p.set("org.mpris.MediaPlayer2.firefox", "Paused")
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify)
}

func TestAnotherSetupForgetsThePause(t *testing.T) {
	g, a, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	g.switchTo(a, "Speakers")
	g.switchTo(a, "Arctis")
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify)
}

func TestTheReturnWithAnotherSetupDoesNotPlay(t *testing.T) {
	g, a, p := newPauseRig(t, pauseConfig, "Arctis")
	g.headset(bluetooth())
	g.switchTo(a, "Speakers")
	g.headset(on(provider.MicLive))
	wantCalls(t, p, "pause "+spotify)
}

func TestNoPauseWithAnotherSetup(t *testing.T) {
	g, _, p := newPauseRig(t, pauseConfig, "Speakers")
	g.headset(bluetooth())
	g.headset(on(provider.MicLive))
	wantCalls(t, p)
}

func TestNoPauseWithoutPauseMedia(t *testing.T) {
	g, _, p := newPauseRig(t, headsetConfig, "Arctis")
	g.headset(bluetooth())
	g.headset(on(provider.MicLive))
	wantCalls(t, p)
}

func TestTheDongleAtTheStartPlaysNothing(t *testing.T) {
	a := &audio{setup: "Arctis"}
	p := &fakePlayer{bus: spotify, status: "Paused"}
	g := newRig(t, pauseConfig, a.answers(), func(d *Deps) { d.Mute = a; d.Player = p })
	g.e.Start()
	g.settle()
	g.headset(headsetOff)
	g.headset(on(provider.MicLive))
	wantCalls(t, p)
}

// A leave that tally sees but does not act on writes why.
func TestASkippedPauseLogsWhy(t *testing.T) {
	g, _, _ := newPauseRig(t, pauseConfig, "Speakers")
	g.headset(bluetooth())
	if got := g.logs.all(); !slices.Contains(got, "headset: the headset went to Bluetooth mode; the headset is not the active setup, so tally does not pause the player") {
		t.Errorf("another setup: logs %q", got)
	}
	a := &audio{setup: "Arctis"}
	g = newRig(t, pauseConfig, a.answers(), func(d *Deps) { d.Mute = a })
	g.e.Start()
	g.settle()
	g.headset(on(provider.MicLive))
	g.headset(bluetooth())
	if got := g.logs.all(); !slices.Contains(got, "headset: the headset went to Bluetooth mode; cannot pause the player on this system") {
		t.Errorf("no player: logs %q", got)
	}
	g.headset(on(provider.MicLive))
}
