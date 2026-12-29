package engine

import (
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/provider"
)

// mixConfig is Dan's Mix dial: voices on the left, music on the right,
// as audio-mix does it. A left turn ("voices") raises the position.
const mixConfig = `{"dials": [{"turn": ["mix", "{direction}", "{step}"], "directions": {"left": "voices", "right": "music"},
	"step": 5, "press": ["mix", "reset"], "status": ["mix", "status"],
	"panel": {"kind": "balance", "left": "Voices", "right": "Music"}, "headset": {"role": "mix"}}]}`

// mixer is audio-mix: a position in -100..100.
type mixer struct {
	mu   sync.Mutex
	pos  int
	hold chan struct{}
	g    *rig
}

func (m *mixer) run(argv []string) command.Output {
	m.mu.Lock()
	h := m.hold
	m.mu.Unlock()
	if h != nil && argv[1] != "status" {
		m.g.r.hold(h)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	step := 5
	if len(argv) > 2 {
		step, _ = strconv.Atoi(argv[2])
	}
	switch argv[1] {
	case "voices":
		m.pos += step
	case "music":
		m.pos -= step
	case "reset":
		m.pos = 0
	}
	m.pos = max(-100, min(100, m.pos))
	return command.Output{Stdout: "position=" + strconv.Itoa(m.pos) + "\n"}
}

func newMixRig(t *testing.T) (*rig, *mixer) {
	t.Helper()
	m := &mixer{}
	g := newRig(t, mixConfig, map[string]func([]string) command.Output{"*": m.run})
	m.g = g
	g.e.Start()
	g.settle()
	g.headset(provider.HeadsetState{Present: true, Connected: true, Battery: 66})
	return g, m
}

func chatWheel(game, chat int) provider.HeadsetState {
	return provider.HeadsetState{Present: true, Connected: true, Battery: 66, Mix: provider.ChatMix{Known: true, Game: game, Chat: chat}}
}

func (g *rig) position() float64 {
	b := g.s.panel(0).Balance
	if !b.HasPosition {
		return -1000
	}
	return b.Position
}

func TestMixPosition(t *testing.T) {
	for _, c := range []struct {
		game, chat int
		right      bool
		want       float64
	}{
		{100, 100, false, 0},
		{100, 0, false, -100}, // the chat off: the left side down
		{0, 100, false, 100},  // the game off: the right side down
		{100, 70, false, -30},
		{45, 100, false, 55},
		{100, 70, true, 30},
		{45, 100, true, -55},
	} {
		if got := MixPosition(provider.ChatMix{Known: true, Game: c.game, Chat: c.chat}, c.right); got != c.want {
			t.Errorf("%d/%d right %v: %v, want %v", c.game, c.chat, c.right, got, c.want)
		}
	}
}

func TestTheWheelSetsTheMix(t *testing.T) {
	g, m := newMixRig(t)
	g.headset(chatWheel(100, 70))
	if p := g.position(); p != -30 || m.pos != -30 {
		t.Errorf("chat at 70: panel %v, mix %d, want -30", p, m.pos)
	}
	g.headset(chatWheel(100, 100))
	g.headset(chatWheel(0, 100))
	if p := g.position(); p != 100 {
		t.Errorf("game off: panel %v, want 100", p)
	}
	g.headset(chatWheel(100, 0))
	if p := g.position(); p != -100 {
		t.Errorf("chat off: panel %v, want -100", p)
	}
	want := []string{"mix status", "mix music 30", "mix voices 30", "mix voices 100", "mix music 200"}
	if c := g.r.took(); !slices.Equal(c, want) {
		t.Errorf("calls %q, want %q", c, want)
	}
}

func TestTheNextWheelMoveWinsOverTheDial(t *testing.T) {
	g, m := newMixRig(t)
	g.headset(chatWheel(100, 90))
	g.feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 3}) // music 15
	if m.pos != -25 {
		t.Fatalf("after the turn: %d", m.pos)
	}
	g.headset(chatWheel(100, 80))
	if p := g.position(); p != -20 || m.pos != -20 {
		t.Errorf("the wheel: panel %v, mix %d, want -20", p, m.pos)
	}
}

func TestOnlyAMoveOfTheWheelCounts(t *testing.T) {
	g, _ := newMixRig(t)
	// The same position again, and other changes, run nothing.
	s := chatWheel(100, 70)
	g.headset(s)
	n := len(g.r.took())
	g.headset(s)
	s.Battery = 60
	g.headset(s)
	if c := g.r.took(); len(c) != n {
		t.Errorf("calls %q after no move", c[n:])
	}
	// A state with no wheel position runs nothing.
	g.headset(provider.HeadsetState{Present: true, Battery: -1})
	g.headset(provider.HeadsetState{Present: true, Connected: true, Battery: 66})
	if c := g.r.took(); len(c) != n {
		t.Errorf("calls %q without a position", c[n:])
	}
	// After a connect again, a move to the position of the dial runs
	// no command.
	g.headset(chatWheel(100, 70))
	if c := g.r.took(); len(c) != n {
		t.Errorf("the same position after a connect: %q", c[n:])
	}
}

func TestWheelMovesInABurstMerge(t *testing.T) {
	g, m := newMixRig(t)
	hold := make(chan struct{})
	m.mu.Lock()
	m.hold = hold
	m.mu.Unlock()
	g.e.Headset(chatWheel(100, 90))
	waitParked(g.e, 1)
	for _, c := range []int{80, 70, 60} {
		g.e.Headset(chatWheel(100, c))
	}
	g.settle()
	release(g.e, hold)
	waitParked(g.e, 1)
	release(g.e, hold)
	g.settle()
	want := []string{"mix status", "mix music 10", "mix music 30"}
	if c := g.r.took(); !slices.Equal(c, want) {
		t.Errorf("calls %q, want %q", c, want)
	}
	if p := g.position(); p != -40 {
		t.Errorf("panel %v, want -40", p)
	}
}

func TestADialWithoutTheRoleIgnoresTheWheel(t *testing.T) {
	m := &mixer{}
	cfg := `{"dials": [{"turn": ["mix", "{direction}", "{step}"], "directions": {"left": "voices", "right": "music"},
		"status": ["mix", "status"], "panel": {"kind": "balance", "left": "Voices", "right": "Music"}}]}`
	g := newRig(t, cfg, map[string]func([]string) command.Output{"*": m.run})
	g.e.Start()
	g.settle()
	g.headset(chatWheel(100, 70))
	if c := g.r.took(); !slices.Equal(c, []string{"mix status"}) {
		t.Errorf("calls %q", c)
	}
}
