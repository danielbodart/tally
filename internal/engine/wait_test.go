package engine

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/media"
)

// lamp is a device with a status command: "st" prints its power, "on"
// turns it on.
type lamp struct {
	mu sync.Mutex
	on bool
}

func (l *lamp) answers() map[string]func([]string) command.Output {
	return map[string]func([]string) command.Output{
		"st": func([]string) command.Output {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.on {
				return command.Output{Stdout: "on\n"}
			}
			return command.Output{Stdout: "off\n"}
		},
		"on":    func([]string) command.Output { l.set(true); return command.Output{} },
		"after": out(""),
	}
}

func (l *lamp) set(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.on = on
}

func count(calls []string, cmd string) int {
	n := 0
	for _, c := range calls {
		if c == cmd {
			n++
		}
	}
	return n
}

// A wait refreshes its source when it starts, after the steps before
// it: a source that a slot already opened, with no trigger, still sees
// the change that the press made.
func TestWaitRefreshesItsSourceWhenItStarts(t *testing.T) {
	l := &lamp{}
	g := newRig(t, `{"keys": [{"status": ["st"], "states": {"on": {"sub": "On"}, "off": {"sub": "Off"}}},
		{"press": {"then": [["on"], {"wait": {"source": {"cmd": ["st"]}, "state": "on"}}, ["after"]]}}]}`, l.answers())
	g.e.Start()
	g.settle()
	if got := g.r.took(); !slices.Equal(got, []string{"st"}) {
		t.Fatalf("calls %q", got)
	}
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 1})
	g.settle()
	if got := g.r.took(); !slices.Equal(got, []string{"st", "on", "st", "after"}) {
		t.Errorf("calls %q", got)
	}
	if f := g.face(0); f.Sub != "On" {
		t.Errorf("the slot of the source: %+v", f)
	}
	// The action log only: no failure.
	want := []string{"key 1: on: done in 0.0 s", "key 1: wait exec st on: checking: off", "key 1: wait exec st on: done in 0.0 s", "key 1: after: done in 0.0 s"}
	if l := g.logs.all(); !slices.Equal(l, want) {
		t.Errorf("logs %q", l)
	}
}

// A wait on a source with a natural topic refreshes it on the topic
// while it is pending, and not after.
func TestWaitRefreshesOnTheTopicOfItsSource(t *testing.T) {
	g := newRig(t, `{"keys": [{"press": {"then": [["pp"], {"wait": {"source": "media", "state": "paused"}}, ["after"]]}}]}`,
		map[string]func([]string) command.Output{"pp": out(""), "after": out("")})
	g.media.set(media.Track{Status: "Playing", Player: "spotify"})
	g.e.Start()
	g.settle()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	if got := g.r.took(); !slices.Equal(got, []string{"pp"}) {
		t.Fatalf("ran on while it plays: %q", got)
	}
	// The wait's listener, and the media module's check of its pause.
	if n := len(g.e.topics["media"].listeners); n != 2 {
		t.Errorf("%d listeners while the wait is pending", n)
	}
	g.media.set(media.Track{Status: "Paused", Player: "spotify"})
	g.t.fire("media")
	g.settle()
	if got := g.r.took(); !slices.Equal(got, []string{"pp", "after"}) {
		t.Errorf("calls %q", got)
	}
	if n := len(g.e.topics["media"].listeners); n != 1 {
		t.Errorf("%d listeners after the wait", n)
	}
}

// A wait with "every" polls a source that has no push and no topic,
// until the state comes; then the poll stops.
func TestWaitPollsWithEvery(t *testing.T) {
	l := &lamp{}
	g := newRig(t, `{"keys": [{"press": {"then": [{"wait": {"source": {"cmd": ["st"]}, "state": "on", "every": "2s"}}, ["after"]]}}]}`,
		l.answers())
	g.e.Start()
	g.settle()
	timers := g.clk.Pending()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	start := count(g.r.took(), "st")
	if start == 0 {
		t.Fatal("the wait did not run the status")
	}
	g.advance(2 * time.Second)
	if n := count(g.r.took(), "st"); n != start+1 {
		t.Errorf("one poll: %d runs, want %d", n, start+1)
	}
	l.set(true)
	g.advance(2 * time.Second)
	if got := g.r.took(); got[len(got)-1] != "after" {
		t.Errorf("calls %q", got)
	}
	runs := count(g.r.took(), "st")
	g.advance(10 * time.Second)
	if n := count(g.r.took(), "st"); n != runs {
		t.Errorf("polled after the wait: %d runs, want %d", n, runs)
	}
	if n := g.clk.Pending(); n != timers {
		t.Errorf("%d timers, want %d", n, timers)
	}
}

// Stop ends the poll of a pending wait.
func TestStopEndsThePollOfAWait(t *testing.T) {
	l := &lamp{}
	g := newRig(t, `{"keys": [{"press": {"wait": {"source": {"cmd": ["st"]}, "state": "on", "every": "1s"}}}]}`, l.answers())
	g.e.Start()
	g.settle()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	g.e.Stop()
	if n := g.clk.Pending(); n != 0 {
		t.Errorf("%d timers after Stop", n)
	}
}
