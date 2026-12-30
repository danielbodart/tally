package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/view"
)

// failConfig has the source key of a device that does not come on by
// itself: its task "Switch on" sends a wake, then waits for the proof,
// 120 s at most, with a hint for the user. Key 1 is a plain key, dial 0
// a dial with a turn.
const failConfig = `{"theme": {"strip": {"progress": true}}, "keys": [
	{"id": "Switch", "label": "Switch", "press": {"all": [
		{"task": "Denon on", "do": [["power", "on"]]},
		{"task": "Switch on", "hint": "Press its power button", "do": [["wake"],
			{"wait": {"source": "display", "state": "on", "timeout": "120s", "reason": "did not turn on in 120 s"}}]}]},
		"states": {"running": {"sub": "…"}, "failed": {"sub": "NO RESPONSE"}}},
	{"id": "Other", "label": "Other", "press": ["other"]}],
	"dials": [{"turn": ["turn", "{direction}"], "directions": {"left": "-", "right": "+"}, "panel": {"kind": "level", "label": "Volume"}}]}`

func newFailRig(t *testing.T) *rig {
	t.Helper()
	g := newRig(t, failConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	g.screen.set("off")
	g.settle()
	return g
}

// failed tells that key i shows the failure mark: the warn face with
// the word of the state "failed".
func failed(g *rig, i int) bool {
	f := g.face(i)
	return f.Warn && f.Reason == "NO RESPONSE"
}

// The task shows its hint while it waits. When the time runs out, the
// task fails with the reason of the wait, and the key keeps the failure
// mark. The mark and the steps do not go by time.
func TestAFailedPressMarksItsKey(t *testing.T) {
	g := newFailRig(t)
	pressKey(g, 0)
	s := g.s.panel(0).Strip
	if s.Count != 2 || s.Steps[0].Name != "Switch on" || s.Steps[0].Status != view.StepRunning || s.Steps[0].Hint != "Press its power button" {
		t.Fatalf("while it waits %+v", s.Steps[:s.Count])
	}
	g.advance(busyFrom)
	if f := g.face(0); f.Sub != "…" || f.Warn {
		t.Fatalf("key while it waits %+v", f)
	}
	g.advance(120 * time.Second)
	s = g.s.panel(0).Strip
	if s.Count != 2 || s.Steps[0].Status != view.StepFailed || s.Steps[0].Detail != "did not turn on in 120 s" {
		t.Fatalf("after 120 s %+v", s)
	}
	if !failed(g, 0) {
		t.Fatalf("key after 120 s %+v", g.face(0))
	}
	g.advance(24 * time.Hour)
	if !failed(g, 0) || g.s.panel(0).Kind != view.PanelStrip {
		t.Fatal("the failure went by time")
	}
}

// When the device comes on in time, the task is done: no failure.
func TestAPressThatEndsWellLeavesNoMark(t *testing.T) {
	g := newFailRig(t)
	pressKey(g, 0)
	g.advance(30 * time.Second)
	g.screen.set("on")
	g.settle()
	if s := g.s.panel(0).Strip; s.Count != 2 || s.Steps[0].Status != view.StepDone || s.Steps[0].Name != "Switch on" {
		t.Fatalf("queue %+v", s.Steps[:s.Count])
	}
	if f := g.face(0); f.Warn {
		t.Errorf("key %+v", f)
	}
}

// An input that starts no steps does its usual work and keeps the failure. A
// turn shows its own view first. A touch or a push closes the steps on the strip,
// and they do not come back there: the mark of the key stays.
func TestAnInputKeepsTheFailure(t *testing.T) {
	for _, c := range []struct {
		name string
		ev   []input.Event
		cmd  string
		back bool // the steps show again
	}{
		{"key", []input.Event{{Kind: input.KeyDown, Index: 1}, {Kind: input.KeyUp, Index: 1}}, "other", true},
		{"turn", []input.Event{{Kind: input.DialTurn, Index: 0, Ticks: 1}}, "turn +", true},
		{"touch", []input.Event{{Kind: input.StripTap, Index: 2}}, "", false},
		{"push", []input.Event{{Kind: input.DialDown, Index: 0}, {Kind: input.DialUp, Index: 0}}, "", false},
		{"a touch, then a turn", []input.Event{{Kind: input.StripTap, Index: 2}, {Kind: input.DialTurn, Index: 0, Ticks: 1}}, "turn +", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newFailRig(t)
			pressKey(g, 0)
			g.advance(120 * time.Second)
			if !failed(g, 0) {
				t.Fatal("no failure mark")
			}
			g.feed(c.ev...)
			g.settle()
			g.advance(g.e.holdFor())
			if !failed(g, 0) {
				t.Errorf("key after the input %+v", g.face(0))
			}
			if back := g.s.panel(0).Kind == view.PanelStrip; back != c.back {
				t.Errorf("the steps show: %t", back)
			}
			if c.cmd != "" && !slices.Contains(g.r.took(), c.cmd) {
				t.Errorf("did not run %q", c.cmd)
			}
		})
	}
}

// The mark of a press with no steps goes at any input, or after
// theme.strip.failMs.
func TestTheMarkOfASingleAction(t *testing.T) {
	for name, end := range map[string]func(g *rig){
		"an input": func(g *rig) { g.feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 1}) },
		"the time": func(g *rig) { g.advance(g.e.failFor()) },
	} {
		g := newRig(t, strings.Replace(failConfig, `"label": "Other", "press": ["other"]`, `"label": "Other", "press": ["bad"], "states": {"failed": {"sub": "NO RESPONSE"}}`, 1),
			map[string]func([]string) command.Output{"*": out(""), "bad": func([]string) command.Output { return command.Output{Code: 1} }})
		g.e.Start()
		g.settle()
		pressKey(g, 1)
		g.advance(time.Minute)
		if !failed(g, 1) {
			t.Fatalf("%s: no mark: %+v", name, g.face(1))
		}
		end(g)
		if f := g.face(1); f.Warn {
			t.Errorf("%s: the mark stays: %+v", name, f)
		}
	}
}

// A second press of the key while it waits stops the first press and
// starts again: the queue shows the new press with its full time, and
// the stop of the first press shows no failure.
func TestAPressAgainStartsAgain(t *testing.T) {
	g := newFailRig(t)
	pressKey(g, 0)
	g.advance(100 * time.Second)
	pressKey(g, 0)
	if got := g.logs.all(); !slices.ContainsFunc(got, func(l string) bool {
		return strings.Contains(l, "Switch: stopped: a new press (Switch) took the work queue")
	}) {
		t.Errorf("logs %q", got)
	}
	g.advance(119 * time.Second)
	if failed(g, 0) {
		t.Fatal("the first press marked the key")
	}
	if s := g.s.panel(0).Strip; s.Steps[0].Name != "Switch on" || s.Steps[0].Status != view.StepRunning {
		t.Fatalf("queue of the second press %+v", s)
	}
	if f := g.face(0); f.Sub != "…" {
		t.Fatalf("key while the second press waits %+v", f)
	}
	g.advance(time.Second)
	if !failed(g, 0) {
		t.Errorf("key after the second press timed out %+v", g.face(0))
	}
	if n := strings.Count(strings.Join(g.r.took(), "\n"), "wake"); n != 2 {
		t.Errorf("wake ran %d times, want 2", n)
	}
}

// A press of another key with a work queue stops the press that waits:
// the user moves away, and the first key does not fail later.
func TestANewPressStopsTheWaitingPress(t *testing.T) {
	g := newRig(t, strings.Replace(failConfig, `"press": ["other"]`,
		`"press": {"all": [{"task": "Denon on", "do": [["power", "on"]]}, {"task": "Other on", "do": [["other"]]}]}`, 1),
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.advance(10 * time.Second)
	pressKey(g, 1)
	if s := g.s.panel(0).Strip; s.Title != "Other" {
		t.Fatalf("queue %+v", s)
	}
	if f := g.face(0); f.Sub == "…" || f.Warn {
		t.Errorf("the first key after the new press %+v", f)
	}
	g.advance(5 * time.Minute)
	if f := g.face(0); f.Warn {
		t.Errorf("the first key later %+v", f)
	}
}

// A key with no state "failed" shows the short failure face, as before.
func TestAKeyWithNoFailedStateWarnsShortly(t *testing.T) {
	g := newRig(t, strings.Replace(failConfig, `, "failed": {"sub": "NO RESPONSE"}`, "", 1),
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.advance(120 * time.Second)
	if f := g.face(0); !f.Warn || f.Reason != "" {
		t.Fatalf("key after the failure %+v", f)
	}
	g.advance(WarnFor * time.Millisecond)
	if f := g.face(0); f.Warn {
		t.Errorf("key after WarnFor %+v", f)
	}
}
