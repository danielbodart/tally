package engine

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
)

// The topics, the intervals and the follow commands through the real
// path: a test events module gives the topics over event streams, the command
// module gives the follow source, and the engine debounces, shares and
// stops them. Ported from the tests of the old triggers package.

// streams is a fake source of event streams: a channel for each open,
// and what it was opened as.
type streams struct {
	mu    sync.Mutex
	opens []string
	chans []chan struct{}
	ctxs  []context.Context
}

func (s *streams) open(ctx context.Context, what string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan struct{})
	s.opens = append(s.opens, what)
	s.chans = append(s.chans, ch)
	s.ctxs = append(s.ctxs, ctx)
	go func() {
		<-ctx.Done()
		s.mu.Lock()
		defer s.mu.Unlock()
		close(ch)
	}()
	return ch
}

func (s *streams) changes(name string) func(context.Context) <-chan struct{} {
	return func(ctx context.Context) <-chan struct{} { return s.open(ctx, name) }
}

func (s *streams) lines(ctx context.Context, argv []string) <-chan struct{} {
	return s.open(ctx, strings.Join(argv, " "))
}

func (s *streams) opened() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.opens...)
}

// send sends one event on the stream opened as what.
func (s *streams) send(what string) {
	s.mu.Lock()
	i := slices.Index(s.opens, what)
	ch := s.chans[i]
	s.mu.Unlock()
	ch <- struct{}{}
}

func (s *streams) contexts() []context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]context.Context(nil), s.ctxs...)
}

// streamRig is a rig whose topics and follow commands come from st.
func streamRig(t *testing.T, cfg string, st *streams) *rig {
	t.Helper()
	answers := map[string]func([]string) command.Output{"*": out("")}
	var g *rig
	g = newRig(t, cfg, answers, func(d *rigSetup) {
		mods, err := module.NewRegistry(
			command.New(command.Options{Run: func(argv []string) command.Output { return g.run(argv) }, Lines: st.lines}),
			events("audio", st.changes("audio")),
			events("media", st.changes("media")))
		if err != nil {
			t.Fatal(err)
		}
		d.Modules = mods
	})
	return g
}

// since gives the commands that ran since the last call, sorted.
func (g *rig) since(from *int) []string {
	all := g.r.took()
	out := append([]string(nil), all[*from:]...)
	*from = len(all)
	slices.Sort(out)
	return out
}

// waitTimer waits until a goroutine of a source set a timer on the
// clock: there are more timers than n.
func waitTimer(g *rig, n int) {
	for g.clk.Pending() <= n {
		runtime.Gosched()
	}
}

// waitCalls waits until the topic's debounce took n events.
func waitCalls(g *rig, topic string, n int) {
	for {
		done := make(chan int)
		g.e.post(func() {
			t := g.e.topics[topic]
			if t == nil || t.d == nil {
				done <- 0
				return
			}
			done <- t.d.Calls()
		})
		if <-done >= n {
			return
		}
		runtime.Gosched()
	}
}

func TestTopicsAreSharedAndDebounced(t *testing.T) {
	st := &streams{}
	g := streamRig(t, `{"keys": [
		{"label": "a1", "status": ["a1"], "refresh": ["audio"]},
		{"label": "a2", "status": ["a2"], "refresh": ["audio"]},
		{"label": "p", "status": ["p"], "refresh": ["media"]},
		{"label": "f1", "status": ["f1"], "refresh": [{"follow": ["f", "x"]}]},
		{"label": "f2", "status": ["f2"], "refresh": [{"follow": ["f", "x"]}]},
		{"label": "g", "status": ["g"], "refresh": [{"follow": ["f", "y"]}]}]}`, st)
	g.e.Start()
	g.settle()
	// One stream for each topic, and one process for each different
	// follow command.
	if got := st.opened(); !slices.Equal(got, []string{"audio", "media", "f x", "f y"}) {
		t.Fatalf("opens %v", got)
	}
	from := 0
	g.since(&from)
	// A burst of three audio events gives one fire, 50 ms after the last.
	for i := range 3 {
		st.send("audio")
		waitCalls(g, "audio", i+1)
		g.advance(20 * time.Millisecond)
	}
	if got := g.since(&from); len(got) != 0 {
		t.Fatalf("fired early: %v", got)
	}
	g.advance(30 * time.Millisecond)
	if got := g.since(&from); !slices.Equal(got, []string{"a1", "a2"}) {
		t.Errorf("audio: %v", got)
	}
	// A line of a follow command runs the statuses that follow it, 50 ms
	// later.
	n := g.clk.Pending()
	st.send("f x")
	waitTimer(g, n)
	g.advance(49 * time.Millisecond)
	if got := g.since(&from); len(got) != 0 {
		t.Fatalf("follow fired early: %v", got)
	}
	g.advance(time.Millisecond)
	if got := g.since(&from); !slices.Equal(got, []string{"f1", "f2"}) {
		t.Errorf("follow: %v", got)
	}
	st.send("media")
	waitCalls(g, "media", 1)
	g.advance(50 * time.Millisecond)
	if got := g.since(&from); !slices.Equal(got, []string{"p"}) {
		t.Errorf("media: %v", got)
	}
	// The stop ends every stream and process.
	g.e.Stop()
	for _, ctx := range st.contexts() {
		<-ctx.Done()
	}
}

func TestStopDropsAPendingFire(t *testing.T) {
	st := &streams{}
	g := streamRig(t, `{"keys": [{"label": "a", "status": ["a"], "refresh": ["audio"]}]}`, st)
	g.e.Start()
	g.settle()
	from := 0
	g.since(&from)
	st.send("audio")
	waitCalls(g, "audio", 1)
	g.e.Stop()
	g.clk.Advance(time.Second)
	if got := g.since(&from); len(got) != 0 {
		t.Errorf("fired after Stop: %v", got)
	}
}

// A direct Fire drops a debounced fire that waits, so the listeners do
// not run twice.
func TestFireDropsAPendingDebounce(t *testing.T) {
	st := &streams{}
	g := streamRig(t, `{"keys": [{"label": "a", "status": ["a"], "refresh": ["audio"]}]}`, st)
	g.e.Start()
	g.settle()
	from := 0
	g.since(&from)
	st.send("audio")
	waitCalls(g, "audio", 1)
	g.e.post(func() { host{g.e}.Fire("audio") })
	g.settle()
	if got := g.since(&from); !slices.Equal(got, []string{"a"}) {
		t.Errorf("fire: %v", got)
	}
	g.advance(time.Second)
	if got := g.since(&from); len(got) != 0 {
		t.Errorf("the debounced fire ran too: %v", got)
	}
}

func TestIntervals(t *testing.T) {
	st := &streams{}
	g := streamRig(t, `{"keys": [
		{"label": "a", "status": ["a"], "refresh": [{"interval": 10}]},
		{"label": "b", "status": ["b"], "refresh": [{"interval": 10}]},
		{"label": "c", "status": ["c"], "refresh": [{"interval": 0.5}]}]}`, st)
	g.e.Start()
	g.settle()
	from := 0
	g.since(&from)
	// Each tick runs its status; small steps let each run end before
	// the next tick, so no refresh merges into a run that runs.
	step := func(d time.Duration) {
		for ; d > 0; d -= 100 * time.Millisecond {
			g.advance(min(d, 100*time.Millisecond))
		}
	}
	step(9999 * time.Millisecond)
	// The first fire is after one period, not at the start.
	if got := g.since(&from); len(got) != 19 || got[0] != "c" {
		t.Errorf("before 10 s: %v", got)
	}
	g.advance(time.Millisecond)
	if got := g.since(&from); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("at 10 s: %v", got)
	}
	step(20 * time.Second)
	if got := g.since(&from); len(got) != 4+40 {
		t.Errorf("at 30 s: %d runs", len(got))
	}
	g.e.Stop()
	g.clk.Advance(time.Minute)
	if got := g.since(&from); len(got) != 0 || g.clk.Pending() != 0 {
		t.Errorf("after Stop: %v, %d timers", got, g.clk.Pending())
	}
}

// With PressOnly, no trigger binds: no stream, no follow process, no
// ticker. A press still runs the status.
func TestPressOnlyBindsNoTrigger(t *testing.T) {
	st := &streams{}
	g := streamRig(t, `{"keys": [{"label": "a", "status": ["a"], "press": ["p"],
		"refresh": ["audio", {"interval": 1}, {"follow": ["f"]}]}]}`, st)
	g.e.d.PressOnly = true
	g.e.Start()
	g.settle()
	from := 0
	if got := g.since(&from); !slices.Equal(got, []string{"a"}) {
		t.Errorf("start: %v", got)
	}
	g.advance(time.Minute)
	if got := st.opened(); slices.Contains(got, "f") || len(g.e.tickers) != 0 {
		t.Errorf("opens %v, %d tickers", got, len(g.e.tickers))
	}
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	if got := g.since(&from); !slices.Equal(got, []string{"a", "p"}) {
		t.Errorf("press: %v", got)
	}
}

// events is a module that gives one topic from a stream of events: each
// value fires the topic, with the debounce of the host. The stream
// starts at the mount and ends at the stop.
func events(topic string, open func(ctx context.Context) <-chan struct{}) module.Module {
	return eventsModule{topic: topic, open: open}
}

type eventsModule struct {
	topic string
	open  func(ctx context.Context) <-chan struct{}
}

func (m eventsModule) Name() string              { return m.topic }
func (m eventsModule) Section() module.Section   { return module.Section{} }
func (m eventsModule) Provides() module.Provides { return module.Provides{Topics: []string{m.topic}} }

func (m eventsModule) Mount(h module.Host, _ any) func() {
	fire := h.Topic(m.topic)
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.open(ctx)
	go func() {
		for range ch {
			fire()
		}
	}()
	return cancel
}
