package engine

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/look/view"
)

// The queue is a log: what waits, what runs, what ended. Each case gives the
// changes of the steps a, b, c and so on: "a" starts a, "a." ends it, "a!"
// fails it and "a-" skips it.
func TestTheOrderOfTheWork(t *testing.T) {
	marks := map[view.StepStatus]string{view.StepRunning: "*", view.StepDone: ".", view.StepFailed: "!"}
	for _, c := range []struct {
		name      string
		steps     int
		changes   string
		all, view string
		top       int
	}{
		{name: "the start", steps: 3, changes: "a", all: "c b a*"},
		{name: "the next step is beside the one that runs", steps: 3, changes: "a a. b", all: "c b* a."},
		{name: "two steps in parallel", steps: 3, changes: "a b", all: "c b* a*"},
		{name: "the one that ends last is first", steps: 3, changes: "a b c b. a.", all: "c* a. b."},
		{name: "a failure in the middle", steps: 4, changes: "a b c a. b! c.", all: "d c. b! a."},
		{name: "a step that did not run", steps: 3, changes: "a a! b- c-", all: "a!"},
		{name: "a very short press", steps: 2, changes: "a. b.", all: "b. a."},
		{name: "more steps than places, at the start", steps: 6, changes: "a", all: "f e d c b a*", view: "d c b a*", top: 2},
		{name: "one step waits beside the log", steps: 7, changes: "a a. b b. c c. d", all: "g f e d* c. b. a.", view: "e d* c. b.", top: 2},
		{name: "near the end", steps: 6, changes: "a a. b b. c c. d d. e e. f", all: "f* e. d. c. b. a.", view: "f* e. d. c."},
		{name: "four run", steps: 6, changes: "a b c d", all: "f e d* c* b* a*", view: "d* c* b* a*", top: 2},
		{name: "three run", steps: 6, changes: "a a. b c d", all: "f e d* c* b* a.", view: "e d* c* b*", top: 1},
		{name: "a failure stays in view", steps: 7, changes: "a a! b b. c c. d", all: "g f e d* c. b. a!", view: "e d* c. a!", top: 3},
		{name: "an old failure at the end", steps: 6, changes: "a a! b b. c c. d d. e e. f f.", all: "f. e. d. c. b. a!", view: "f. e. d. a!", top: 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := &press{started: map[string]time.Time{}, finished: map[string]time.Time{}}
			for i := range c.steps {
				p.steps = append(p.steps, core.Step{Path: strconv.Itoa(i), Name: string(rune('a' + i))})
			}
			var now time.Time
			for _, ch := range strings.Fields(c.changes) {
				now = now.Add(time.Second)
				st := core.StepRunning
				switch ch[1:] {
				case ".":
					st = core.StepDone
				case "!":
					st = core.StepFailed
				case "-":
					st = core.StepSkipped
				}
				p.stepped(now, strconv.Itoa(int(ch[0]-'a')), st, core.Result{})
			}
			text := func(ens []workEntry) string {
				var out []string
				for _, en := range ens {
					out = append(out, en.label+marks[en.status])
				}
				return strings.Join(out, " ")
			}
			if c.view == "" {
				c.view = c.all
			}
			w := work{run: p}
			if s := w.shown(); text(s.entries) != c.all || text(s.view) != c.view || s.top != c.top {
				t.Errorf("%q, in view %q, from %d; want %q, %q, %d", text(s.entries), text(s.view), s.top, c.all, c.view, c.top)
			}
		})
	}
}
