package engine

import (
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
)

// keySourceConfig has an input key A, a Controls key that shows and
// tests the state of A, and a list whose dot follows A.
const keySourceConfig = `{"keys": [
	{"id": "A", "status": ["s0"], "refresh": ["audio"], "states": {"live": {"sub": "LIVE"}, "standby": {"sub": "ASLEEP"}}},
	{"label": "Controls", "status": {"first": [{"source": "key", "args": ["A"], "when": ["live"]}, {"cmd": ["none"]}]},
		"states": {"live": {"sub": "{label}"}, "default": {"tone": "dim"}},
		"press": {"if": {"source": {"source": "key", "args": ["A"]}, "state": "live"}, "then": ["go"]}}
	],
	"dials": [{"list": {"source": {"cmd": ["inputs"]}, "label": "Input", "value": "code", "select": ["pick", "{value}"],
		"live": {"MPLAY": {"source": "key", "args": ["A"]}}}}]}`

// A key can show and test the state of another key, by its id. A list
// marks the items whose status is live with a dot, apart from the item
// now.
func TestTheStateOfAKey(t *testing.T) {
	o := &outputs{m: map[string]string{"s0": "standby", "none": "none"}}
	g := newRig(t, keySourceConfig, map[string]func([]string) command.Output{
		"inputs": inputs(1),
		"*":      o.answer,
	})
	g.e.Start()
	g.settle()
	if f := g.face(1); f.Tone != "dim" {
		t.Fatalf("A asleep: %+v", f)
	}
	if p := g.s.panel(0).List; p.Cur != "Google TV" || !p.CurNow || !p.HasLive || p.CurLive {
		t.Fatalf("A asleep: %+v", p)
	}
	g.feed(input.Event{Kind: input.KeyDown, Index: 1}, input.Event{Kind: input.KeyUp, Index: 1})
	if slices.Contains(g.r.took(), "go") {
		t.Fatal("the press ran with A asleep")
	}
	o.set("s0", "live\nlabel=Sky")
	g.refresh()
	if f := g.face(1); f.Sub != "Sky" || f.Tone == "dim" {
		t.Fatalf("A live: %+v", f)
	}
	if p := g.s.panel(0).List; !p.CurNow || !p.CurLive {
		t.Fatalf("A live: %+v", p)
	}
	g.feed(input.Event{Kind: input.KeyDown, Index: 1}, input.Event{Kind: input.KeyUp, Index: 1})
	if !slices.Contains(g.r.took(), "go") {
		t.Fatal("the press did not run with A live")
	}
}
