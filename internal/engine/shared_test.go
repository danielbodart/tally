package engine

import (
	"slices"
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/provider"
)

// Two keys with the same status share one source: it runs once at the
// start and once for a press of either, and both keys draw each time.
func TestKeysWithOneStatusShareItsSource(t *testing.T) {
	var mu sync.Mutex
	shown := "Speakers live"
	g := newRig(t, `{"keys": [
		{"label": "Speakers", "status": ["output"], "press": ["set", "Speakers"], "refresh": ["audio"],
		 "states": {"Speakers live": {"sub": "Active"}, "default": {"sub": "Ready"}}},
		{"label": "Headset", "status": ["output"], "press": ["set", "Headset"], "refresh": ["audio"],
		 "states": {"Headset live": {"sub": "Active"}, "default": {"sub": "Ready"}}}]}`,
		map[string]func([]string) provider.Result{
			"output": func([]string) provider.Result {
				mu.Lock()
				defer mu.Unlock()
				return provider.Result{Stdout: shown + "\n"}
			},
			"set Headset": func([]string) provider.Result {
				mu.Lock()
				defer mu.Unlock()
				shown = "Headset live"
				return provider.Result{}
			},
		})
	g.e.Start()
	g.settle()
	if got := g.r.took(); !slices.Equal(got, []string{"output"}) {
		t.Fatalf("ran %v at the start, want one run", got)
	}
	if g.face(0).Sub != "Active" || g.face(1).Sub != "Ready" {
		t.Errorf("start: %q %q", g.face(0).Sub, g.face(1).Sub)
	}
	g.s.mu.Lock()
	draws := g.s.keyDraws[0]
	g.s.mu.Unlock()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 1})
	g.settle()
	if got := g.r.took(); !slices.Equal(got, []string{"output", "set Headset", "output"}) { // all calls so far
		t.Errorf("ran %v", got)
	}
	// The press of the Headset key draws the Speakers key too.
	if g.face(0).Sub != "Ready" || g.face(1).Sub != "Active" {
		t.Errorf("after the press: %q %q", g.face(0).Sub, g.face(1).Sub)
	}
	g.s.mu.Lock()
	if g.s.keyDraws[0] == draws {
		t.Error("the Speakers key did not draw")
	}
	g.s.mu.Unlock()
	// One fire of the topic that both keys follow runs the source once.
	g.t.fire(config.TopicAudio)
	g.settle()
	if got := g.r.took(); len(got) != 4 {
		t.Errorf("ran %v after the audio fire, want one more run", got)
	}
}
