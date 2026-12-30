package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// stripKey is a key whose press has three steps; the second fails.
const stripKey = `"keys": [{"label": "Sky", "press": {"then": [["power", "on"], ["input", "sat"], ["wake"]]}}],
	"dials": [{"press": ["dial"], "panel": {"kind": "level", "label": "Volume"}}]`

func stripAnswers() map[string]func([]string) command.Output {
	return map[string]func([]string) command.Output{
		"power on":  out(""),
		"input sat": func([]string) command.Output { return command.Output{Code: 1, Stderr: "the receiver is offline\n"} },
		"*":         out(""),
	}
}

func pressKey(g *rig, i int) {
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: i})
	g.e.Feed(input.Event{Kind: input.KeyUp, Index: i})
	g.settle()
}

func TestStripShowsTheFailedStep(t *testing.T) {
	g := newRig(t, `{`+stripKey+`}`, stripAnswers())
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	for i := 0; i < 4; i++ {
		p := g.s.panel(i)
		if p.Kind != view.PanelStrip || p.Strip.Part != i || p.Last != (i == 3) {
			t.Fatalf("panel %d %+v", i, p)
		}
	}
	s := g.s.panel(0).Strip
	want := []view.StripStep{{Name: "power on", Status: view.StepDone}, {Name: "input sat", Status: view.StepFailed},
		{Name: "wake", Status: view.StepSkipped}}
	if s.Kind != view.StripError || s.Title != "Sky" || s.Count != 3 || s.Focus != 1 || s.Reason != "the receiver is offline" {
		t.Fatalf("strip %+v", s)
	}
	for i, w := range want {
		if s.Steps[i] != w {
			t.Errorf("step %d %+v, want %+v", i, s.Steps[i], w)
		}
	}
	// A dial push closes it, and does not press the dial.
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelLevel {
		t.Fatalf("after a push %+v", p)
	}
	for _, c := range g.r.took() {
		if c == "dial" {
			t.Error("the push pressed the dial")
		}
	}
}

func TestStripErrorGoesAfterItsTimeAndAtATouch(t *testing.T) {
	g := newRig(t, `{"theme": {"strip": {"errorMs": 3000}}, `+stripKey+`}`, stripAnswers())
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.advance(2999 * time.Millisecond)
	if g.s.panel(2).Kind != view.PanelStrip {
		t.Fatal("gone too soon")
	}
	g.advance(time.Millisecond)
	if p := g.s.panel(2); p.Kind != view.PanelBlank {
		t.Fatalf("after the time %+v", p)
	}
	pressKey(g, 0)
	g.e.Feed(input.Event{Kind: input.StripTap, Index: 3})
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelLevel {
		t.Fatalf("after a touch %+v", p)
	}
}

func TestStripErrorsOff(t *testing.T) {
	g := newRig(t, `{"theme": {"strip": {"errors": false}}, `+stripKey+`}`, stripAnswers())
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	if p := g.s.panel(0); p.Kind != view.PanelLevel {
		t.Fatalf("panel %+v", p)
	}
}

// A single action that fails keeps the warn face of its key: no strip.
func TestStripSkipsASingleAction(t *testing.T) {
	g := newRig(t, `{"keys": [{"label": "Play", "press": ["input", "sat"]}, {"label": "One", "press": {"then": [["input", "sat"]]}}],
		"dials": [{"press": ["dial"], "panel": {"kind": "level", "label": "Volume"}}]}`, stripAnswers())
	g.e.Start()
	g.settle()
	for i := 0; i < 2; i++ {
		pressKey(g, i)
		if p := g.s.panel(0); p.Kind != view.PanelLevel {
			t.Fatalf("key %d: panel %+v", i, p)
		}
	}
}

// The work queue shows each step while the press runs: a wait on a
// source checks. It stays the hold time after the press ends well.
func TestStripProgress(t *testing.T) {
	g := newRig(t, `{"theme": {"strip": {"progress": true}}, "keys": [{"label": "Sky",
		"press": {"then": [["power", "on"], {"wait": {"source": "display", "state": "on"}}, ["wake"]]}}]}`,
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	s := g.s.panel(1).Strip
	if g.s.panel(1).Kind != view.PanelStrip || s.Kind != view.StripProgress || !s.Queue || s.Count != 3 || s.Done != 1 {
		t.Fatalf("while it waits %+v", s)
	}
	want := []view.StepStatus{view.StepDone, view.StepRunning, view.StepPending}
	for i, w := range want {
		if s.Steps[i].Status != w {
			t.Errorf("step %d %v, want %v", i, s.Steps[i].Status, w)
		}
	}
	if s.Steps[1].Name != "wait display on" {
		t.Errorf("wait step %q", s.Steps[1].Name)
	}
	g.screen.set("on")
	g.settle()
	if p := g.s.panel(1); p.Kind != view.PanelStrip || p.Strip.Done != 3 {
		t.Fatalf("at the end %+v", p.Strip)
	}
	g.advance(2 * time.Second)
	if p := g.s.panel(1); p.Kind != view.PanelBlank {
		t.Fatalf("after the end %+v", p)
	}
}

// A failed step stays on the work queue until a touch, with the
// reason. The steps that landed go after the hold time.
func TestWorkQueueKeepsAFailure(t *testing.T) {
	answers := stripAnswers()
	g := newRig(t, `{"theme": {"strip": {"progress": true}}, "keys": [{"label": "Sky",
		"press": {"all": [["power", "on"], ["input", "sat"]]}}]}`, answers)
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.advance(time.Minute)
	s := g.s.panel(0).Strip
	// The step that went well went after the hold time; the failure
	// stays.
	if s.Kind != view.StripError || !s.Queue || s.Reason != "the receiver is offline" || s.Count != 1 || s.Steps[0].Status != view.StepFailed {
		t.Fatalf("after a minute %+v", s)
	}
	g.feed(input.Event{Kind: input.StripTap, Index: 0})
	if g.s.panel(0).Kind == view.PanelStrip {
		t.Fatal("open after a touch")
	}
}

// Each step of a press goes to the log: what went out, what was
// confirmed and in what time, and what has no check.
func TestTheActionLog(t *testing.T) {
	g := newRig(t, `{"keys": [{"label": "Sky", "press": {"then": [["power", "on"], {"wait": {"source": "display", "state": "on"}}, ["wake"]]}}]}`,
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.clk.Advance(1500 * time.Millisecond)
	g.screen.set("on")
	g.settle()
	want := []string{"Sky: power on: done in 0.0 s", "Sky: wait display on: done in 1.5 s", "Sky: wake: done in 0.0 s"}
	if l := g.logs.all(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
}

// The configuration mode takes the strip.
func TestStripGoesInTheConfigurationMode(t *testing.T) {
	g := newRig(t, `{`+stripKey+`}`, stripAnswers())
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.e.Feed(input.Event{Kind: input.StripTap, Index: 0})
	g.settle()
	pressKey(g, 0)
	g.e.post(func() { g.e.deck.enter() })
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelWheel {
		t.Fatalf("panel %+v", p)
	}
}

// Coloured error output shows as plain text.
func TestStripReasonIsPlain(t *testing.T) {
	answers := stripAnswers()
	answers["input sat"] = func([]string) command.Output {
		return command.Output{Code: 1, Stderr: "\x1b[1;31merror:\x1b[0m the\treceiver\x07 is offline\n\x1b[0m"}
	}
	g := newRig(t, `{`+stripKey+`}`, answers)
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	if s := g.s.panel(0).Strip; s.Reason != "error: the receiver is offline" {
		t.Fatalf("reason %q", s.Reason)
	}
}

// A failed step after the steps that show takes the last place.
func TestStripShowsAFailedStepAfterTheRow(t *testing.T) {
	steps := `["s1"], ["s2"], ["s3"], ["s4"], ["s5"], ["s6"], ["s7"], ["s8"], ["s9"], ["input", "sat"], ["s11"]`
	g := newRig(t, `{"keys": [{"label": "Long", "press": {"then": [`+steps+`]}}]}`, stripAnswers())
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	s := g.s.panel(0).Strip
	if s.Count != view.MaxStripSteps || s.Total != 11 || s.Focus != view.MaxStripSteps-1 {
		t.Fatalf("strip %+v", s)
	}
	if st := s.Steps[s.Focus]; st.Name != "input sat" || st.Status != view.StepFailed || s.Reason != "the receiver is offline" {
		t.Fatalf("focus %+v %q", st, s.Reason)
	}
}

// The chord works while the strip shows: its first push closes the view
// and still counts.
func TestStripKeepsTheChord(t *testing.T) {
	g := newRig(t, `{`+stripKey+`}`, stripAnswers())
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	if g.s.panel(0).Kind != view.PanelStrip {
		t.Fatal("no strip")
	}
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 3})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 3})
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelWheel {
		t.Fatalf("panel %+v", p)
	}
	for _, c := range g.r.took() {
		if c == "dial" {
			t.Error("the chord pressed the dial")
		}
	}
}

// Two presses run: the end of the first does not take away the progress
// of the second.
func TestStripProgressOfTwoPresses(t *testing.T) {
	g := newRig(t, `{"theme": {"strip": {"progress": true}}, "keys": [
		{"label": "One", "press": {"then": [["a"], {"wait": {"source": "display", "state": "on"}}]}},
		{"label": "Two", "press": {"then": [["b"], {"wait": {"delay": "5s"}}]}}]}`,
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	pressKey(g, 1)
	if s := g.s.panel(0).Strip; s.Title != "Two" {
		t.Fatalf("strip %+v", s)
	}
	g.screen.set("on")
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelStrip || p.Strip.Title != "Two" {
		t.Fatalf("after the first ends %+v", p)
	}
	g.advance(5 * time.Second)
	g.advance(2 * time.Second)
	if p := g.s.panel(0); p.Kind == view.PanelStrip {
		t.Fatalf("after the second ends %+v", p)
	}
}

// An if shows its test as a step, and the step that did not run as
// skipped.
func TestStripShowsAnIf(t *testing.T) {
	g := newRig(t, `{"keys": [{"label": "Sky", "press": {"if": {"source": "display", "state": "on"},
		"then": ["input", "sat"], "else": ["b"]}}]}`, stripAnswers())
	g.e.Start()
	g.settle()
	// The test waits for the first state of its source.
	pressKey(g, 0)
	g.screen.set("on")
	g.settle()
	s := g.s.panel(0).Strip
	want := []view.StripStep{{Name: "if display on", Status: view.StepDone}, {Name: "input sat", Status: view.StepFailed},
		{Name: "b", Status: view.StepSkipped}}
	if s.Kind != view.StripError || s.Count != 3 || s.Focus != 1 {
		t.Fatalf("strip %+v", s)
	}
	for i, w := range want {
		if s.Steps[i] != w {
			t.Errorf("step %d %+v, want %+v", i, s.Steps[i], w)
		}
	}
}

// taskConfig has a key whose press has three tasks: "Sky on" (an IR
// code with no check, then a wait that checks it), "Denon on" (one
// checked step), and "TV standby" (an if that skips its step: the task
// does no work, so it does not show).
const taskConfig = `{"theme": {"strip": {"progress": true}}, "keys": [{"label": "Sky", "press": {"all": [
	{"task": "Sky on", "do": [["ir", "power"], {"wait": {"source": "display", "state": "on"}}]},
	{"task": "Denon on", "do": [["power", "on"]]},
	{"task": "TV standby", "do": [{"if": {"source": "display", "state": "standby"}, "then": ["standby", "tv"]}]}]}}]}`

// A task is one entry of the work queue, whatever its steps are. Each
// entry that ended well goes after the hold time, while the others
// stay. When all have gone, the strip shows the panels again.
func TestWorkQueueTasks(t *testing.T) {
	g := newRig(t, taskConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	g.screen.set("off")
	g.settle()
	s := g.s.panel(0).Strip
	if s.Count != 2 || s.Steps[0].Name != "Sky on" || s.Steps[0].Status != view.StepRunning || s.Steps[1].Name != "Denon on" || s.Steps[1].Status != view.StepDone {
		t.Fatalf("while Sky wakes %+v", s.Steps[:s.Count])
	}
	g.advance(1900 * time.Millisecond)
	if s := g.s.panel(0).Strip; s.Count != 2 {
		t.Fatalf("Denon on went before its hold time: %+v", s.Steps[:s.Count])
	}
	g.advance(100 * time.Millisecond)
	if s := g.s.panel(0).Strip; s.Count != 1 || s.Steps[0].Name != "Sky on" || s.Steps[0].Status != view.StepRunning {
		t.Fatalf("after the hold time of Denon on: %+v", s.Steps[:s.Count])
	}
	g.screen.set("on")
	g.settle()
	if s := g.s.panel(0).Strip; g.s.panel(0).Kind != view.PanelStrip || s.Count != 1 || s.Steps[0].Status != view.StepDone {
		t.Fatalf("Sky on %+v", s.Steps[:s.Count])
	}
	g.advance(1900 * time.Millisecond)
	if g.s.panel(0).Kind != view.PanelStrip {
		t.Fatal("Sky on went before its hold time")
	}
	g.advance(100 * time.Millisecond)
	if p := g.s.panel(0); p.Kind == view.PanelStrip {
		t.Fatalf("the queue stays %+v", p.Strip)
	}
}

// With more entries than fit, the failure, then the work that runs,
// then the work that waits show first, in their order, and the last
// place counts the others.
func TestWorkQueueOverflow(t *testing.T) {
	answers := stripAnswers()
	answers["*"] = out("")
	g := newRig(t, `{"theme": {"strip": {"progress": true}}, "keys": [{"label": "All", "press": {"all": [
		["a"], ["b"], ["input", "sat"], {"wait": {"source": "display", "state": "on"}}, ["c"],
		{"then": [{"wait": {"source": "display", "state": "on"}}, ["d"]]}]}}]}`, answers)
	g.e.Start()
	g.settle()
	pressKey(g, 0)
	s := g.s.panel(0).Strip
	names := []string{}
	for _, st := range s.Steps[:s.Count] {
		names = append(names, st.Name)
	}
	if want := []string{"input sat", "wait display on", "wait display on"}; !slices.Equal(names, want) || s.More != 4 {
		t.Fatalf("shown %q, more %d", names, s.More)
	}
}

// The volume takes the strip from the steps of a press for its hold time.
// Then the steps come back, if the press still runs. A touch does the same.
func TestTheStepsComeBack(t *testing.T) {
	turn := input.Event{Kind: input.DialTurn, Index: 0, Ticks: 1}
	for name, dial := range map[string]string{"big": `, "big": {}`, "panel": ""} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t, strings.TrimSuffix(taskConfig, "}")+`, "dials": [{"turn": ["vol"], "panel": {"kind": "level", "label": "Volume"}`+dial+`}]}`,
				map[string]func([]string) command.Output{"*": out("")})
			g.e.Start()
			g.settle()
			g.screen.set("off")
			pressKey(g, 0)
			steps := func(when string, want bool) {
				t.Helper()
				if got := g.s.panel(0).Kind == view.PanelStrip; got != want {
					t.Errorf("%s: the steps show: %t", when, got)
				}
			}
			steps("the press runs", true)
			g.feed(turn)
			steps("after a turn", false)
			g.advance(1500 * time.Millisecond)
			g.feed(turn)
			g.advance(1900 * time.Millisecond)
			steps("1.9 s after the last turn", false)
			g.advance(100 * time.Millisecond)
			steps("2 s after the last turn", true)
			g.feed(input.Event{Kind: input.StripTap, Index: 1})
			steps("after a touch", false)
			g.advance(2 * time.Second)
			steps("2 s after the touch", true)
			g.feed(turn)
			g.screen.set("on")
			g.settle()
			g.advance(5 * time.Second)
			steps("the press ended well", false)
		})
	}
}

// The ring of a step that runs is at the same place as the ring of the key.
func TestTheRingsGoTogether(t *testing.T) {
	g := newRig(t, taskConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	g.screen.set("off")
	pressKey(g, 0)
	for _, d := range []int{200, 400, 700} {
		g.advance(ms(d))
		if key, step := g.face(0).Hold, g.s.panel(0).Strip.Lap; key == 0 || !near(key, step) {
			t.Errorf("after %d ms more: the ring of the key %v, of the step %v", d, key, step)
		}
	}
	g.screen.set("on")
	g.settle()
	draws := g.s.keyDraws[0]
	g.advance(ms(400))
	if g.s.keyDraws[0] != draws {
		t.Error("the ring ticks after the end")
	}
}

// A key that a person still holds shows that it runs: the ring that laps
// takes the place of the full ring of the hold.
func TestAHeldKeyThatRuns(t *testing.T) {
	g := newRig(t, `{"keys": [{"id": "Off", "longPress": {"wait": {"source": {"source": "display"}, "state": "on"}}}]}`,
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	g.screen.set("off")
	g.feed(input.Event{Kind: input.KeyDown, Index: 0})
	for n := 0; g.face(0).Hold < 1; n++ {
		if n > 100 {
			t.Fatal("the hold never fills")
		}
		g.advance(ms(40))
	}
	g.advance(ms(600))
	if f := g.face(0); f.Sub != view.RunningWord || f.Hold >= 1 || f.RingTone != theme.RunningTone {
		t.Errorf("held, and it runs: %+v", f)
	}
	g.screen.set("on")
	g.settle()
	if f := g.face(0); f.Sub == view.RunningWord || f.Hold != 1 {
		t.Errorf("held, after the end: %+v", f)
	}
}
