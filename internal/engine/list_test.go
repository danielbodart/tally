package engine

import (
	"testing"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
)

// listDial is a list dial over a command status that prints a list by
// the list convention, with the input now at index 1.
const listDial = `{"dials": [{"list": {"source": {"cmd": ["inputs"]}, "label": "Input", "value": "code",
	"select": ["pick", "{value}", "{item}", "{index}"]}}]}`

func inputs(now int) func([]string) command.Output {
	return out("ready\ncount=3\nlabel.0=Sky\ncode.0=SAT\nlabel.1=Google TV\ncode.1=MPLAY\nlabel.2=Blu-ray\ncode.2=BD\nindex=" +
		string(rune('0'+now)) + "\n")
}

func TestListDialScrollsSelectsAndRests(t *testing.T) {
	now := 1
	answers := map[string]func([]string) command.Output{
		"inputs": func(a []string) command.Output { return inputs(now)(a) },
		"*":      out(""),
	}
	g := newRig(t, listDial, answers)
	g.e.Start()
	g.settle()
	p := g.s.panel(0).List
	if p.Cur != "Google TV" || !p.CurNow || p.Index != 1 || p.Count != 3 || p.Browsing {
		t.Fatalf("at the start %+v", p)
	}
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 5})
	g.settle()
	if p := g.s.panel(0).List; p.Cur != "Blu-ray" || !p.Browsing || p.PrevNow != true {
		t.Fatalf("after a turn %+v", p)
	}
	// The press selects the item at the cursor; the source then tells it
	// is the item now, and the cursor rests on it.
	now = 2
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.settle()
	if got := g.r.took(); got[len(got)-2] != "pick BD Blu-ray 2" {
		t.Fatalf("calls %q", got)
	}
	if p := g.s.panel(0).List; p.Cur != "Blu-ray" || !p.CurNow || p.Browsing {
		t.Fatalf("after the select %+v", p)
	}
	// With no turn for the idle time, the cursor goes back to the item now.
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: -2})
	g.settle()
	if p := g.s.panel(0).List; p.Cur != "Sky" {
		t.Fatalf("after a turn back %+v", p)
	}
	g.advance(5000 * 1e6)
	if p := g.s.panel(0).List; p.Cur != "Blu-ray" || p.Browsing {
		t.Fatalf("after the idle time %+v", p)
	}
}
