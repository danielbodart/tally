package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
)

// sleepConfig has a key, the two chord dials and a dial that turns.
const sleepConfig = `{"keys": [{"label": "Mic", "press": ["k"]}],
	"dials": [{"press": ["mic"]}, {"turn": ["vol", "{direction}"], "press": ["d1"]}, null, {"press": ["pause"]}],
	` + sleepOnDisplay + `}`

func newSleepRig(t *testing.T, cfg string) *rig {
	t.Helper()
	g := newRig(t, cfg, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	return g
}

// display sets the fake display: "off" or "on".
func (g *rig) display(off bool) {
	if off {
		g.screen.set("off")
	} else {
		g.screen.set("on")
	}
	g.settle()
}

func (g *rig) keyDown(i int) { g.feed(input.Event{Kind: input.KeyDown, Index: i}) }
func (g *rig) keyUp(i int)   { g.feed(input.Event{Kind: input.KeyUp, Index: i}) }

func (g *rig) wakes() []string {
	var out []string
	for _, l := range g.logs.all() {
		if strings.HasPrefix(l, "deck wakes") || strings.HasPrefix(l, "deck sleeps") {
			out = append(out, l)
		}
	}
	return out
}

func TestSleepsAndWakesWithTheDisplay(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	if !g.s.sleeping() {
		t.Fatal("awake with the display off")
	}
	g.display(true) // again: nothing more
	g.display(false)
	if g.s.sleeping() {
		t.Fatal("asleep with the display on")
	}
	// A wake by the display has no quiet time.
	g.keyDown(0)
	if g.calls("k") != 1 {
		t.Errorf("the press after a display wake did not act: %q", g.r.took())
	}
	want := []string{"deck sleeps: the display is off", "deck wakes: the display is on"}
	if w := g.wakes(); !slices.Equal(w, want) {
		t.Errorf("logs %q", w)
	}
}

func TestAnyInputWhileAsleepOnlyWakes(t *testing.T) {
	for _, c := range []struct {
		name  string
		ev    input.Event
		cause string
	}{
		{"key down", input.Event{Kind: input.KeyDown, Index: 0}, "key 0"},
		{"key up", input.Event{Kind: input.KeyUp, Index: 0}, "key 0"},
		{"dial down", input.Event{Kind: input.DialDown, Index: 1}, "dial 1 push"},
		{"chord dial up", input.Event{Kind: input.DialUp, Index: 0}, "dial 0 push"},
		{"dial turn", input.Event{Kind: input.DialTurn, Index: 1, Ticks: 1}, "dial 1 turn"},
		{"strip tap", input.Event{Kind: input.StripTap, Index: 1}, "strip tap 1"},
		{"touch", input.Event{Kind: input.Touch, Index: -1}, "strip touch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newSleepRig(t, sleepConfig)
			g.display(true)
			g.feed(c.ev)
			if g.s.sleeping() {
				t.Error("still asleep")
			}
			if n := len(g.r.took()); n != 0 {
				t.Errorf("acted: %q", g.r.took())
			}
			if w := g.wakes(); len(w) != 2 || w[1] != "deck wakes: "+c.cause {
				t.Errorf("logs %q", w)
			}
		})
	}
}

func TestQuietTimeSwallowsTheWakingTouch(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	g.keyDown(0) // wakes
	g.advance(100 * time.Millisecond)
	g.keyUp(0)
	g.advance(100 * time.Millisecond)
	g.keyDown(0) // in the quiet time: swallowed
	g.advance(49 * time.Millisecond)
	g.feed(input.Event{Kind: input.StripTap, Index: 1}) // 249 ms: swallowed
	g.advance(151 * time.Millisecond)
	g.keyUp(0) // 400 ms: the release of a swallowed push
	if n := len(g.r.took()); n != 0 {
		t.Fatalf("acted in the quiet time: %q", g.r.took())
	}
	g.keyDown(0)
	if g.calls("k") != 1 {
		t.Errorf("the press after the quiet time did not act")
	}
}

func TestQuietTimeEndsAtQuietMs(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	g.keyDown(0)
	g.advance(249 * time.Millisecond)
	g.feed(input.Event{Kind: input.DialDown, Index: 1}, input.Event{Kind: input.DialUp, Index: 1})
	g.advance(time.Millisecond)
	g.feed(input.Event{Kind: input.StripTap, Index: 1})
	if c := g.r.took(); !slices.Equal(c, []string{"d1"}) {
		t.Errorf("calls %q", c)
	}
}

func TestTurnsExtendTheQuietTime(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	turn := input.Event{Kind: input.DialTurn, Index: 1, Ticks: 1}
	// A nudge: 5 steps 50 ms apart.
	for i := range 5 {
		if i > 0 {
			g.advance(50 * time.Millisecond)
		}
		g.feed(turn)
	}
	// 200 ms now; the quiet time lasts to 100 ms after the last step.
	g.advance(99 * time.Millisecond)
	g.feed(input.Event{Kind: input.StripTap, Index: 1})
	if n := len(g.r.took()); n != 0 {
		t.Fatalf("acted in the quiet time: %q", g.r.took())
	}
	g.advance(time.Millisecond)
	g.feed(turn)
	if g.calls("vol up") != 1 {
		t.Errorf("the turn after the quiet time did not act: %q", g.r.took())
	}
}

func TestQuietTimeHasAMaximum(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	turn := input.Event{Kind: input.DialTurn, Index: 1, Ticks: 1}
	g.feed(turn)
	for elapsed := 50 * time.Millisecond; elapsed < time.Second; elapsed += 50 * time.Millisecond {
		g.advance(50 * time.Millisecond)
		g.feed(turn)
	}
	if n := len(g.r.took()); n != 0 {
		t.Fatalf("acted before the maximum: %q", g.r.took())
	}
	g.advance(50 * time.Millisecond) // 1000 ms
	g.feed(turn)
	if g.calls("vol up") != 1 {
		t.Errorf("the turn at the maximum did not act: %q", g.r.took())
	}
}

func TestQuietTimesComeFromTheConfig(t *testing.T) {
	g := newSleepRig(t, `{"keys": [{"press": ["k"]}], "sleep": {"source": "display", "state": "off", "quietMs": 0}}`)
	g.display(true)
	g.keyDown(0) // only wakes
	g.keyUp(0)
	g.keyDown(0)
	if g.calls("k") != 1 {
		t.Errorf("calls %q", g.r.took())
	}
}

func TestLateReleaseIsSwallowed(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	g.down(1) // wakes
	g.advance(5 * time.Second)
	g.up(1)
	g.keyUp(0) // a release with no swallowed push does nothing anyway
	g.pressDial(1)
	if c := g.r.took(); !slices.Equal(c, []string{"d1"}) {
		t.Errorf("calls %q", c)
	}
}

func TestChordDialsDoNotPressAfterTheSleep(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.down(0) // held when the display goes off
	g.display(true)
	g.display(false)
	g.up(0)
	if n := len(g.r.took()); n != 0 {
		t.Errorf("a chord dial pressed at its release: %q", g.r.took())
	}
	// The chord's second push wakes the deck: no configuration mode.
	g.down(3)
	g.display(true)
	g.down(0) // wakes
	g.down(3)
	g.advance(2 * time.Second)
	g.up(0)
	g.up(3)
	if g.inMode() || len(g.r.took()) != 0 {
		t.Errorf("mode %v, calls %q", g.inMode(), g.r.took())
	}
}

func TestDisplayWakeKeepsTheQuietTimeOfADeckWake(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	g.keyDown(0) // wakes; GNOME wakes too
	g.advance(50 * time.Millisecond)
	g.display(false)
	g.advance(50 * time.Millisecond)
	g.keyUp(0)
	g.pressDial(1)
	if n := len(g.r.took()); n != 0 {
		t.Errorf("acted in the quiet time: %q", g.r.took())
	}
	want := []string{"deck sleeps: the display is off", "deck wakes: key 0"}
	if w := g.wakes(); !slices.Equal(w, want) {
		t.Errorf("logs %q", w)
	}
}

func TestSleepSavesAndLeavesTheConfigurationMode(t *testing.T) {
	g := newModeRig(t)
	g.chord()
	g.pick(t, "Panels", "Pad top")
	g.turnDial(2, -1)
	g.display(true)
	if g.inMode() || len(g.saved) != 1 {
		t.Errorf("mode %v, saved %+v", g.inMode(), g.saved)
	}
	if !g.s.sleeping() {
		t.Error("awake")
	}
	if !slices.Contains(g.logs.all(), "configuration mode: saved (the display is off)") {
		t.Errorf("logs %q", g.logs.all())
	}
}

func TestLostDeckStaysAsleep(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	g.feed(input.Event{Kind: input.Lost})
	if !g.s.sleeping() {
		t.Error("a lost deck woke")
	}
}

// With no "sleep", the deck never sleeps: the source is not even open.
func TestSleepOff(t *testing.T) {
	g := newSleepRig(t, `{"keys": [{"press": ["k"]}]}`)
	g.display(true)
	if g.s.sleeping() {
		t.Error("asleep with no sleep")
	}
	g.keyDown(0)
	if g.calls("k") != 1 {
		t.Errorf("calls %q", g.r.took())
	}
}

// The sleep follows any source and state by name, and a state that is
// not the sleep's wakes the deck: "none" (no display known) too.
func TestSleepFollowsAnyStateOfItsSource(t *testing.T) {
	g := newSleepRig(t, `{"keys": [{"press": ["k"]}], "sleep": {"source": "display", "state": "standby"}}`)
	g.screen.set("off")
	g.settle()
	if g.s.sleeping() {
		t.Fatal("asleep in a state that is not the sleep's")
	}
	g.screen.set("standby")
	g.settle()
	if !g.s.sleeping() {
		t.Fatal("awake in the sleep's state")
	}
	g.screen.set("none")
	g.settle()
	if g.s.sleeping() {
		t.Fatal("asleep with no display")
	}
	g.screen.set("standby")
	g.settle()
	g.screen.set("")
	g.settle()
	want := []string{"deck sleeps: the display is standby", "deck wakes: the display is none",
		"deck sleeps: the display is standby", "deck wakes: the display is not standby"}
	if w := g.wakes(); !slices.Equal(w, want) {
		t.Errorf("log %q, want %q", w, want)
	}
}

// swallowed tells if the engine swallows an event, on its loop. Today a
// key release and the release of a dial that is not a chord dial do
// nothing, so only this shows that their releases are swallowed.
func (g *rig) swallowed(ev input.Event) bool {
	var got bool
	g.e.post(func() { got = g.e.deck.swallow(ev) })
	g.settle()
	return got
}

func TestReleaseOfASwallowedPushIsSwallowed(t *testing.T) {
	g := newSleepRig(t, sleepConfig)
	g.display(true)
	g.keyDown(2)
	g.feed(input.Event{Kind: input.DialDown, Index: 2})
	g.advance(5 * time.Second)
	for _, ev := range []input.Event{{Kind: input.KeyUp, Index: 2}, {Kind: input.DialUp, Index: 2}} {
		if !g.swallowed(ev) {
			t.Errorf("%+v acted", ev)
		}
		if g.swallowed(ev) {
			t.Errorf("a second %+v was swallowed", ev)
		}
	}
	// A new push means that the release was lost: it acts.
	g.display(true)
	g.keyDown(2)
	g.advance(5 * time.Second)
	if g.swallowed(input.Event{Kind: input.KeyDown, Index: 2}) {
		t.Error("a new push was swallowed")
	}
	if g.swallowed(input.Event{Kind: input.KeyUp, Index: 2}) {
		t.Error("the release of a new push was swallowed")
	}
}
