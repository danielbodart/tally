package display

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

var ref = core.SourceRef{Name: Source}

// fakeWatcher is a driver that the test moves.
type fakeWatcher struct {
	tells chan Power
	told  chan struct{}
	ended chan struct{}
}

func newWatcher() *fakeWatcher {
	return &fakeWatcher{tells: make(chan Power), told: make(chan struct{}), ended: make(chan struct{})}
}

func (w *fakeWatcher) Watch(ctx context.Context, tell func(Power)) {
	go func() {
		defer close(w.ended)
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-w.tells:
				tell(p)
				w.told <- struct{}{}
			}
		}
	}()
}

// rig is the module on a fake host, with a watcher of the source.
type rig struct {
	t      *testing.T
	h      *modtest.Host
	w      *fakeWatcher
	states []state.State
}

func newRig(t *testing.T, w *fakeWatcher) *rig {
	t.Helper()
	g := &rig{t: t, h: modtest.New(t0), w: w}
	o := Options{}
	if w != nil {
		o.Watcher = w
	}
	g.h.Mount(New(o), nil)
	g.h.OnLoop(func() {
		g.h.Watch(ref, func(s state.State) { g.states = append(g.states, s) })
	})
	t.Cleanup(g.h.Close)
	return g
}

// tell gives a power to the module, as the driver does.
func (g *rig) tell(p Power) {
	g.w.tells <- p
	// tell posted before told: the settle waits for the post.
	<-g.w.told
	g.h.Settle()
}

// took gives the state names that the source emitted, and the topics
// that fired, and forgets them.
func (g *rig) took() (names, fires []string) {
	g.h.OnLoop(func() {
		for _, s := range g.states {
			names = append(names, s.Name)
		}
		g.states = nil
		fires = g.h.Fires()
	})
	return names, fires
}

func TestTheSourceFollowsThePower(t *testing.T) {
	g := newRig(t, newWatcher())
	if names, _ := g.took(); len(names) != 0 {
		t.Fatalf("a state before the driver told one: %q", names)
	}
	g.tell(On)
	g.tell(Off)
	g.tell(Off) // the same again: an emit, but no fire
	g.tell(On)
	names, fires := g.took()
	if want := []string{"on", "off", "off", "on"}; !slices.Equal(names, want) {
		t.Errorf("states %q, want %q", names, want)
	}
	if want := []string{Topic, Topic, Topic}; !slices.Equal(fires, want) {
		t.Errorf("fires %q, want %q", fires, want)
	}
	if logs := g.h.Logs(); len(logs) != 0 {
		t.Errorf("logs %q", logs)
	}
}

// A source that opens late gets the power now.
func TestALateOpenGetsThePowerNow(t *testing.T) {
	g := newRig(t, newWatcher())
	g.tell(Off)
	var got []string
	g.h.OnLoop(func() {
		g.h.CloseSource(ref)
		g.h.Watch(ref, func(s state.State) { got = append(got, s.Name) })
	})
	g.h.Settle()
	if want := []string{"off"}; !slices.Equal(got, want) {
		t.Errorf("states %q, want %q", got, want)
	}
}

// No session bus or no Mutter is the state "none": a quiet state, with
// no failure, no report and no log, however often the driver tells it.
func TestNoBusIsAQuietState(t *testing.T) {
	g := newRig(t, newWatcher())
	for range 3 {
		g.tell(None)
	}
	names, fires := g.took()
	if want := []string{"none", "none", "none"}; !slices.Equal(names, want) {
		t.Errorf("states %q, want %q", names, want)
	}
	if want := []string{Topic}; !slices.Equal(fires, want) {
		t.Errorf("fires %q, want %q", fires, want)
	}
	if logs := g.h.Logs(); len(logs) != 0 {
		t.Errorf("logs %q", logs)
	}
	var reports []core.Result
	g.h.OnLoop(func() { reports = g.h.Reports(ref) })
	if len(reports) != 0 {
		t.Errorf("reports %+v", reports)
	}
}

// With no driver, the state is "none" at once, and nothing runs.
func TestNoDriverIsNone(t *testing.T) {
	g := newRig(t, nil)
	names, _ := g.took()
	if want := []string{"none"}; !slices.Equal(names, want) {
		t.Errorf("states %q, want %q", names, want)
	}
}

// A refresh has nothing to observe: it ends at once, with no emit.
func TestRefreshEndsAtOnce(t *testing.T) {
	g := newRig(t, newWatcher())
	g.tell(On)
	g.took()
	done := false
	g.h.OnLoop(func() { g.h.RefreshSource(ref, func() { done = true }) })
	if names, _ := g.took(); !done || len(names) != 0 {
		t.Errorf("done %v, states %q", done, names)
	}
}

// The stop of the module ends the watch.
func TestStopEndsTheWatch(t *testing.T) {
	w := newWatcher()
	g := newRig(t, w)
	g.h.Close()
	select {
	case <-w.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch did not end")
	}
}

func TestProvidesAndSamples(t *testing.T) {
	m := New(Options{})
	p := m.Provides()
	if !slices.Equal(p.Sources, []string{"display"}) || !slices.Equal(p.Topics, []string{"display"}) || len(p.Actions) != 0 {
		t.Errorf("provides %+v", p)
	}
	if s := m.Section(); s.Key != "" {
		t.Errorf("a section %q", s.Key)
	}
	var names []string
	for _, s := range New(Options{}).(*mod).Samples(Source) {
		names = append(names, s.State.Name)
	}
	if want := []string{"on", "off", "none"}; !slices.Equal(names, want) {
		t.Errorf("samples %q", names)
	}
}
