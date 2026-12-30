package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/view"
)

// second is a second surface: it shows one key and the work queue.
type second struct {
	key    *keyModel
	subs   []string
	waits  int
	events []string
}

func (s *second) draw()                         { s.subs = append(s.subs, s.key.face(0).Sub) }
func (s *second) wait(time.Duration) func()     { s.waits++; return func() { s.waits-- } }
func (s *second) ended(p *press, _ core.Result) { s.events = append(s.events, "ended "+p.title) }

// Two surfaces share the state of a key and the work queue. A press of
// one stops the press of the other, and both show its steps.
func TestTwoSurfacesShareTheKeysAndTheWorkQueue(t *testing.T) {
	g := newRig(t, strings.Replace(failConfig, `"press": ["other"]`,
		`"press": {"all": [{"task": "Denon on", "do": [["power", "on"]]}, {"task": "Other on", "do": [["other"]]}]}`, 1),
		map[string]func([]string) command.Output{"*": out("")})
	two := &second{key: g.e.keys[0]}
	two.key.viewers = append(two.key.viewers, two)
	shown := ""
	g.e.work.viewers = append(g.e.work.viewers, func() { shown = g.e.work.run.title })
	g.e.Start()
	g.settle()

	// The deck presses key 0: the second surface shows that it runs.
	pressKey(g, 0)
	if two.waits != 1 || !slices.Contains(two.subs, "…") || shown != "Switch" {
		t.Fatalf("second surface: %d waits, subs %q, work %q", two.waits, two.subs, shown)
	}
	first := g.e.work.run
	if s := g.s.panel(0).Strip; g.s.panel(0).Kind != view.PanelStrip || s.Title != "Switch" {
		t.Fatalf("the deck has no work queue: %+v", g.s.panel(0))
	}

	// The second surface presses the same key: the deck shows that press.
	g.e.post(func() { g.e.keys[0].press(two) })
	g.settle()
	if s := g.s.panel(0).Strip; g.s.panel(0).Kind != view.PanelStrip || s.Title != "Switch" || g.e.work.run == first || !first.stopped {
		t.Errorf("the deck does not show the press of the other surface: %+v", g.s.panel(0))
	}

	// The deck presses key 1: that stops the press of the second surface.
	pressKey(g, 1)
	if shown != "Other" || len(two.events) != 0 {
		t.Errorf("work %q, events %q", shown, two.events)
	}
	if s := g.s.panel(0).Strip; s.Title != "Other" {
		t.Errorf("queue of the deck %+v", s)
	}
}
