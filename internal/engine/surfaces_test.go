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

// second is a second surface: it shows one key, and the queue of its own
// presses.
type second struct {
	key    *keyModel
	subs   []string
	waits  int
	events []string
}

func (s *second) draw()                                                { s.subs = append(s.subs, s.key.face(0).Sub) }
func (s *second) wait(time.Duration) func()                            { s.waits++; return func() { s.waits-- } }
func (s *second) tookQueue(p *press)                                   { s.events = append(s.events, "took "+p.title) }
func (s *second) lostQueue(p *press)                                   { s.events = append(s.events, "lost "+p.title) }
func (s *second) ended(p *press, _ core.Result)                        { s.events = append(s.events, "ended "+p.title) }
func (s *second) stepped(*press, string, core.StepStatus, core.Result) {}

// Two surfaces share the state of a key and the work queue. A press of
// one stops the press of the other, and only its own surface shows it.
func TestTwoSurfacesShareTheKeysAndTheWorkQueue(t *testing.T) {
	g := newRig(t, strings.Replace(failConfig, `"press": ["other"]`,
		`"press": {"all": [{"task": "Denon on", "do": [["power", "on"]]}, {"task": "Other on", "do": [["other"]]}]}`, 1),
		map[string]func([]string) command.Output{"*": out("")})
	two := &second{key: g.e.keys[0]}
	two.key.viewers = append(two.key.viewers, two)
	g.e.Start()
	g.settle()

	// The deck presses key 0: the second surface shows that it runs.
	pressKey(g, 0)
	if two.waits != 1 || !slices.Contains(two.subs, "…") || len(two.events) != 0 {
		t.Fatalf("second surface: %d waits, subs %q, events %q", two.waits, two.subs, two.events)
	}
	if s := g.s.panel(0).Strip; g.s.panel(0).Kind != view.PanelStrip || s.Title != "Switch" {
		t.Fatalf("the deck has no work queue: %+v", g.s.panel(0))
	}

	// The second surface presses the same key: the queue of the deck
	// closes, and the press of the second surface waits.
	g.e.post(func() { g.e.keys[0].press(two) })
	g.settle()
	if g.s.panel(0).Kind == view.PanelStrip {
		t.Errorf("the deck still shows the stopped press: %+v", g.s.panel(0))
	}

	// The deck presses key 1: the second surface loses its queue.
	pressKey(g, 1)
	if want := []string{"took Switch", "lost Switch"}; !slices.Equal(two.events, want) {
		t.Errorf("events %q, want %q", two.events, want)
	}
	if s := g.s.panel(0).Strip; s.Title != "Other" {
		t.Errorf("queue of the deck %+v", s)
	}
}
