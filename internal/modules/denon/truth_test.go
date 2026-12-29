package denon

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	wire "github.com/danielbodart/tally/driver/denon"
	"github.com/danielbodart/tally/driver/denon/denontest"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
)

// The tests of this file run the module over the real driver and a
// fake receiver on TCP. The driver has its own fake clock, with the
// real gaps: the test moves it. The receiver's own value must win over
// the change that an action shows.

type truthRig struct {
	t   *testing.T
	h   *modtest.Host
	rx  *denontest.Receiver
	clk *clock.Fake

	mu   sync.Mutex
	seen map[string][]state.State
}

func newTruthRig(t *testing.T) *truthRig {
	rx, err := denontest.New()
	if err != nil {
		t.Fatal(err)
	}
	g := &truthRig{t: t, h: modtest.New(t0), rx: rx, clk: clock.NewFake(t0), seen: map[string][]state.State{}}
	g.h.Mount(New(Options{Dial: func(host string, port int, log func(string)) Conn {
		return netWith(host, port, log, wire.WithClock(g.clk), wire.WithGap(wire.Gap, wire.PowerOnGap))
	}}), Config{Receivers: []Receiver{{ID: "room", Host: rx.Host(), Port: rx.Port()}}})
	t.Cleanup(func() {
		g.h.Close()
		_ = rx.Close()
	})
	return g
}

func (g *truthRig) watch(name string, args ...string) string {
	ref := core.SourceRef{Name: name, Args: args}
	key := ref.String()
	g.h.OnLoop(func() {
		g.h.Watch(ref, func(st state.State) {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.seen[key] = append(g.seen[key], st)
		})
	})
	return key
}

// states gives the states of a source so far. It does not settle: an
// action can wait in the driver.
func (g *truthRig) states(key string) []state.State {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.seen[key])
}

func (g *truthRig) last(key string) state.State {
	s := g.states(key)
	if len(s) == 0 {
		return state.State{}
	}
	return s[len(s)-1]
}

// until waits until ok gives true. With move, it moves the driver's
// clock by one gap at each step.
func (g *truthRig) until(what string, move bool, ok func() bool) {
	g.t.Helper()
	for range 2000 {
		if ok() {
			return
		}
		if move {
			g.clk.Advance(wire.Gap)
		}
		time.Sleep(2 * time.Millisecond)
	}
	g.t.Fatalf("never: %s", what)
}

// ready waits for the replies to all the queries.
func (g *truthRig) ready(inputs string) {
	g.until("the input list", true, func() bool { return get(g.last(inputs), "count") == "12" })
}

// act runs an action, and moves the clock until it ends.
func (g *truthRig) act(name string, args ...string) core.Result {
	g.t.Helper()
	ch := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: name, Args: args}, func(r core.Result) { ch <- r })
	var r core.Result
	g.until(name+" ends", true, func() bool {
		select {
		case r = <-ch:
			return true
		default:
			return false
		}
	})
	return r
}

// A: the receiver ignores the command and sends no reply. The query
// after the command reads the old value, the same value as before, and
// it corrects the change that the action showed.
func TestTruthIgnoredCommand(t *testing.T) {
	g := newTruthRig(t)
	inputs, volume := g.watch(InputsSource), g.watch(VolumeSource)
	g.ready(inputs)
	g.rx.Ignore("MV")
	r := g.act(VolumeAction, "+2")
	if r.Failed() || r.State == nil || get(*r.State, "volume") != "27.5" {
		t.Fatalf("result %+v", r)
	}
	g.until("the receiver's volume", true, func() bool { return get(g.last(volume), "volume") == "25.5" })
	got := g.rx.Got()
	if !slices.Contains(got, "MV275") || got[len(got)-1] != "MV?" {
		t.Errorf("got %q", got)
	}
	shown := false
	for _, s := range g.states(volume) {
		shown = shown || get(s, "volume") == "27.5"
	}
	if !shown {
		t.Error("the change never showed")
	}
}

// B: the receiver drops the connection after the command. The source
// shows offline, and no old "on" comes back before a new connection.
func TestTruthDropAfterCommand(t *testing.T) {
	g := newTruthRig(t)
	inputs, power := g.watch(InputsSource), g.watch(PowerSource)
	g.ready(inputs)
	g.rx.DropOn("MV275")
	if r := g.act(VolumeAction, "+2"); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	g.until("offline", false, func() bool { return g.last(power).Name == "offline" })
	// The backoff waits on the driver's clock, which stays: no new
	// connection.
	time.Sleep(50 * time.Millisecond)
	if s := g.last(power); s.Name != "offline" {
		t.Errorf("power %+v", s)
	}
}

// C: a push comes while the command waits for its gap. The action
// changes only the volume: the pushed input stays.
func TestTruthPushDuringTheGap(t *testing.T) {
	g := newTruthRig(t)
	inputs, live, volume := g.watch(InputsSource), g.watch(LiveSource, "GAME"), g.watch(VolumeSource)
	g.ready(inputs)
	// A raw query starts a gap. The clock stops at the write, so the
	// gap does not end.
	ch := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: RawAction, Args: []string{"SSINFFRM ?"}}, func(r core.Result) { ch <- r })
	g.until("the raw query ends", true, func() bool { return len(ch) == 1 })
	if r := <-ch; r.Failed() {
		t.Fatalf("raw %+v", r)
	}
	vol := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: VolumeAction, Args: []string{"+2"}}, func(r core.Result) { vol <- r })
	time.Sleep(50 * time.Millisecond)
	if got := g.rx.Got(); slices.Contains(got, "MV275") {
		t.Fatalf("no gap: %q", got)
	}
	g.rx.Set("SIGAME")
	g.until("the push", false, func() bool { return g.last(live).Name == "live" })
	g.until("the volume action ends", true, func() bool { return len(vol) == 1 })
	if r := <-vol; r.Failed() {
		t.Fatalf("volume %+v", r)
	}
	g.until("the volume", true, func() bool { return get(g.last(volume), "volume") == "27.5" })
	s := g.states(live)
	for i, st := range s {
		if st.Name == "live" {
			for _, later := range s[i+1:] {
				if later.Name != "live" {
					t.Errorf("the push went away: %+v", s)
				}
			}
			break
		}
	}
}
