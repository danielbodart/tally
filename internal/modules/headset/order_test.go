package headset

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/media"
)

const spotify = "org.mpris.MediaPlayer2.spotify"

// slowPlayer is playerctld's active player. A pause waits for the test,
// so the rules can ask for the next action while it runs.
type slowPlayer struct {
	mu     sync.Mutex
	status string
	calls  []string
	hold   chan struct{}
	// out tells that a held pause goes on, so the test can settle.
	out chan struct{}
	h   *modtest.Host
}

func (p *slowPlayer) Active(context.Context) (string, string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return spotify, p.status, true, nil
}

func (p *slowPlayer) Pause(context.Context, string) error {
	p.mu.Lock()
	hold := p.hold
	p.mu.Unlock()
	if hold != nil {
		unpark := p.h.Park()
		<-hold
		unpark()
		p.out <- struct{}{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, "pause")
	p.status = "Paused"
	return nil
}

func (p *slowPlayer) Play(context.Context, string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, "play")
	p.status = "Playing"
	return nil
}

func (p *slowPlayer) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calls)
}

// newMediaRig mounts the media module with the slow player, and the
// headset module with pauseMedia, with the headset as the active setup
// and on the dongle.
func newMediaRig(t *testing.T) (*rig, *slowPlayer) {
	t.Helper()
	g := &rig{t: t, h: modtest.New(t0), d: &dongle{}, key: &keySource{}, sec: pauseSection(), results: map[string]func() core.Result{}}
	t.Cleanup(g.h.Close)
	p := &slowPlayer{status: "Playing", h: g.h, out: make(chan struct{}, 1)}
	g.h.OnLoop(func() { g.h.Source(module.KeySource("headset").Name, g.key) })
	g.h.Mount(media.New(media.Options{Player: p}), nil)
	g.h.Mount(New(Options{Dongle: g.d}), g.sec)
	g.setup("Arctis")
	g.tell(on(MicLive))
	return g, p
}

// release lets the held pause go on, and settles.
func (p *slowPlayer) release(hold chan struct{}) {
	p.mu.Lock()
	p.hold = nil
	p.mu.Unlock()
	close(hold)
	<-p.out
	p.h.Settle()
}

// holdOf tells what the media module holds: media.forget-pause gives
// "forgot" when it held a pause, else "none". It drops the hold.
func holdOf(g *rig) string {
	r := g.h.Run(core.ActionRef{Name: media.ForgetPause})
	if r.State == nil {
		return ""
	}
	return r.State.Name
}

func bluetooth() State {
	s := on(MicLive)
	s.Bluetooth = true
	return s
}

// The headset goes to Bluetooth mode and then off while the pause still
// runs: the forget comes after the pause, so no hold stays.
func TestAFastOffAfterBluetoothLeavesNoHold(t *testing.T) {
	for range 50 {
		g, p := newMediaRig(t)
		hold := make(chan struct{})
		p.mu.Lock()
		p.hold = hold
		p.mu.Unlock()
		g.tell(bluetooth())
		g.tell(off)
		p.release(hold)
		if got := holdOf(g); got != "none" {
			t.Fatalf("after Bluetooth and off, the hold is %q", got)
		}
		if c := p.got(); !slices.Equal(c, []string{"pause"}) {
			t.Fatalf("player calls %q", c)
		}
		want := []string{"headset: the headset went to Bluetooth mode; paused spotify",
			"headset: the headset is off; tally forgets its pause of spotify"}
		if l := g.logs(); !slices.Equal(l, want) {
			t.Fatalf("logs %q, want %q", l, want)
		}
	}
}

// Bluetooth, back and Bluetooth again while the first pause still runs:
// the actions run in that order, so the player plays again and then
// pauses, and the hold is the second pause.
func TestAFastBluetoothBackAndBluetoothRunsInOrder(t *testing.T) {
	for range 50 {
		g, p := newMediaRig(t)
		hold := make(chan struct{})
		p.mu.Lock()
		p.hold = hold
		p.mu.Unlock()
		g.tell(bluetooth())
		g.tell(on(MicLive))
		g.tell(bluetooth())
		p.release(hold)
		if c := p.got(); !slices.Equal(c, []string{"pause", "play", "pause"}) {
			t.Fatalf("player calls %q", c)
		}
		if got := holdOf(g); got != "forgot" {
			t.Fatalf("the second pause holds nothing: %q", got)
		}
	}
}
