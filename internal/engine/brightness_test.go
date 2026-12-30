package engine

import (
	"context"
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/input"
)

// brightnessDial is a dial of the built-in brightness: a turn steps it,
// a press dims it and brings it back.
const brightnessDial = `{"dials": [{"panel": {"kind": "level", "label": "Deck"},
	"status": {"source": "deck.brightness"},
	"directions": {"left": "-", "right": "+"}, "step": 5,
	"turn": {"action": "deck.brightness", "args": ["{direction}{step}"]},
	"press": {"action": "deck.brightness", "args": ["toggle", "10"]}}]`

type saves struct {
	mu   sync.Mutex
	list []config.Look
}

func (s *saves) save(l config.Look) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, l)
	return nil
}

func (s *saves) all() []config.Look {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]config.Look(nil), s.list...)
}

func brightnessRig(t *testing.T, extra string) (*rig, *saves) {
	sv := &saves{}
	text := brightnessDial + extra + `}`
	g := newRig(t, text, nil, func(s *rigSetup) { s.Save = sv.save })
	g.e.Start()
	g.settle()
	return g, sv
}

func TestBrightnessDialTurnsAndSaves(t *testing.T) {
	g, sv := brightnessRig(t, `, "brightness": 60`)
	if p := g.s.panel(0); !p.Level.HasValue || p.Level.Value != 60 {
		t.Fatalf("panel %+v", p.Level)
	}
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 2})
	g.settle()
	if _, b := g.s.look(); b != 70 {
		t.Errorf("brightness %d, want 70", b)
	}
	if p := g.s.panel(0); p.Level.Value != 70 {
		t.Errorf("panel %v, want 70", p.Level.Value)
	}
	if n := len(sv.all()); n != 0 {
		t.Fatalf("saved %d times before the quiet time", n)
	}
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 10})
	g.settle()
	g.advance(saveAfter)
	got := sv.all()
	if len(got) != 1 || got[0].Brightness != 100 {
		t.Fatalf("saves %+v, want one save at 100", got)
	}
}

func TestBrightnessToggleDimsAndComesBack(t *testing.T) {
	g, _ := brightnessRig(t, `, "brightness": 80`)
	press := func() {
		g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
		g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
		g.settle()
	}
	press()
	if _, b := g.s.look(); b != 10 {
		t.Fatalf("brightness %d after a toggle, want 10", b)
	}
	press()
	if _, b := g.s.look(); b != 80 {
		t.Fatalf("brightness %d after a second toggle, want 80", b)
	}
}

// The sleep does not change the level: a turn while the deck sleeps
// only wakes it, and a change by an action while it sleeps shows at the
// wake (the surface keeps it).
func TestBrightnessKeepsTheSleep(t *testing.T) {
	g, _ := brightnessRig(t, `, "brightness": 50, `+sleepOnDisplay)
	g.screen.set("off")
	g.settle()
	if !g.s.sleeping() {
		t.Fatal("not asleep")
	}
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 1})
	g.settle()
	if p := g.s.panel(0); p.Level.Value != 50 {
		t.Errorf("a waking turn changed the level to %v", p.Level.Value)
	}
	if g.s.sleeping() {
		t.Error("the turn did not wake the deck")
	}
}

func TestBrightnessStopSavesAChangeThatWaits(t *testing.T) {
	g, sv := brightnessRig(t, `, "brightness": 50`)
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: -1})
	g.settle()
	g.e.Stop()
	if got := sv.all(); len(got) != 1 || got[0].Brightness != 45 {
		t.Fatalf("saves %+v, want one save at 45", got)
	}
}

func TestBrightnessArguments(t *testing.T) {
	for _, bad := range [][]string{nil, {"x"}, {"+x"}, {"101"}, {"toggle", "200"}, {"1", "2"}} {
		if _, err := parseBrightness(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	for _, good := range [][]string{{"+5"}, {"-5"}, {"40"}, {"toggle"}, {"toggle", "5"}} {
		if _, err := parseBrightness(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}

// While the configuration mode shows, the action records the level; it
// applies when the mode ends, unless a saved edit in the mode changed
// the brightness.
func TestBrightnessWaitsForTheMode(t *testing.T) {
	g, sv := brightnessRig(t, `, "brightness": 50`)
	set := func(args ...string) {
		t.Helper()
		if r := g.e.exec.Run(context.Background(), core.ActionRef{Name: core.Brightness, Args: args}, nil); r.Failed() {
			t.Fatalf("%v: %+v", args, r)
		}
		g.settle()
	}
	g.e.post(func() { g.e.deck.enter() })
	g.settle()
	set("30")
	set("+5")
	g.e.post(func() { g.e.deck.leave(false, "test") })
	g.settle()
	if p := g.s.panel(0); p.Level.Value != 35 {
		t.Fatalf("after the mode %v, want 35", p.Level.Value)
	}
	g.advance(saveAfter)
	if got := sv.all(); len(got) != 1 || got[0].Brightness != 35 {
		t.Fatalf("saves %+v", got)
	}
	// A saved edit in the mode wins.
	g.e.post(func() { g.e.deck.enter() })
	g.settle()
	set("80")
	g.e.post(func() {
		g.e.deck.mode.edit.Brightness = 60
		g.e.deck.leave(true, "test")
	})
	g.settle()
	if p := g.s.panel(0); p.Level.Value != 60 {
		t.Fatalf("after a saved edit %v, want 60", p.Level.Value)
	}
}
