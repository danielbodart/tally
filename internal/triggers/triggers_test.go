package triggers

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/provider"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func TestDebounceVectors(t *testing.T) {
	var b struct {
		Debounce []struct {
			Window int
			Calls  []int
			Fires  []int
		}
	}
	golden.JSON(t, "vectors/behaviour.json", &b)
	if len(b.Debounce) == 0 {
		t.Fatal("no vectors")
	}
	for _, c := range b.Debounce {
		clk := clock.NewFake(t0)
		var fires []int
		d := newDebouncer(clk, time.Duration(c.Window)*time.Millisecond, func() {
			fires = append(fires, int(clk.Now().Sub(t0)/time.Millisecond))
		})
		at := 0
		for _, call := range c.Calls {
			clk.Advance(time.Duration(call-at) * time.Millisecond)
			at = call
			d.call()
		}
		clk.Advance(10 * time.Second)
		if !slices.Equal(fires, c.Fires) {
			t.Errorf("calls %v: fires %v, want %v", c.Calls, fires, c.Fires)
		}
	}
}

func TestBackoff(t *testing.T) {
	var b Backoff
	var got []time.Duration
	for range 7 {
		got = append(got, b.Next(time.Second))
	}
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30}
	for i := range want {
		want[i] *= time.Second
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if w := b.Next(31 * time.Second); w != time.Second {
		t.Errorf("after a long run: %v", w)
	}
	if w := b.Next(30 * time.Second); w != 2*time.Second {
		t.Errorf("a run of exactly 30 s does not reset: %v", w)
	}
}

// events is a fake source: a channel for each open, and the argv it was
// opened with.
type events struct {
	mu    sync.Mutex
	opens []string
	chans []chan struct{}
	ctxs  []context.Context
}

func (e *events) open(ctx context.Context, what string) <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	ch := make(chan struct{})
	e.opens = append(e.opens, what)
	e.chans = append(e.chans, ch)
	e.ctxs = append(e.ctxs, ctx)
	go func() {
		<-ctx.Done()
		e.mu.Lock()
		defer e.mu.Unlock()
		close(ch)
	}()
	return ch
}

func (e *events) Changes(ctx context.Context) <-chan struct{} { return e.open(ctx, "changes") }
func (e *events) Lines(ctx context.Context, argv []string) <-chan struct{} {
	return e.open(ctx, strings.Join(argv, " "))
}
func (e *events) Now(context.Context) (provider.MediaTrack, bool, error) {
	return provider.MediaTrack{}, false, nil
}

func (e *events) send(i int) {
	e.mu.Lock()
	ch := e.chans[i]
	e.mu.Unlock()
	ch <- struct{}{}
}

// recorder is a post function that keeps what ran.
type recorder struct {
	mu  sync.Mutex
	ran []string
}

func (r *recorder) post(f func()) { f() }

func (r *recorder) listener(name string) func() {
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.ran = append(r.ran, name)
	}
}

func (r *recorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.ran
	r.ran = nil
	slices.Sort(out)
	return out
}

// waitCalls waits until the source's goroutine has taken n events. It
// waits for a state, not for a time.
func waitCalls(h Hub, id string, n int) {
	hb := h.(*hub)
	for {
		hb.mu.Lock()
		d := hb.sources[id].d
		hb.mu.Unlock()
		d.mu.Lock()
		c := d.calls
		d.mu.Unlock()
		if c >= n {
			return
		}
		runtime.Gosched()
	}
}

func TestSharedAndDebounced(t *testing.T) {
	clk := clock.NewFake(t0)
	audio, media, follow := &events{}, &events{}, &events{}
	r := &recorder{}
	h := New(audio, media, follow, clk, r.post)
	h.On(config.Trigger{Kind: config.TriggerAudio}, r.listener("a1"))
	h.On(config.Trigger{Kind: config.TriggerAudio}, r.listener("a2"))
	h.On(config.Trigger{Kind: config.TriggerPlayer}, r.listener("p"))
	h.On(config.Trigger{Kind: config.TriggerFollow, Argv: config.Argv{"f", "x"}}, r.listener("f1"))
	h.On(config.Trigger{Kind: config.TriggerFollow, Argv: config.Argv{"f", "x"}}, r.listener("f2"))
	h.On(config.Trigger{Kind: config.TriggerFollow, Argv: config.Argv{"f", "y"}}, r.listener("g"))
	if len(audio.opens) != 1 || len(media.opens) != 1 || strings.Join(follow.opens, ",") != "f x,f y" {
		t.Fatalf("opens: %v %v %v", audio.opens, media.opens, follow.opens)
	}
	// A burst of three audio events gives one fire, 50 ms after the last.
	for i := range 3 {
		audio.send(0)
		waitCalls(h, "audio", i+1)
		clk.Advance(20 * time.Millisecond)
	}
	if got := r.take(); len(got) != 0 {
		t.Fatalf("fired early: %v", got)
	}
	clk.Advance(30 * time.Millisecond)
	if got := r.take(); !slices.Equal(got, []string{"a1", "a2"}) {
		t.Errorf("audio: %v", got)
	}
	follow.send(0)
	waitCalls(h, "follow\x00f\x00x", 1)
	clk.Advance(50 * time.Millisecond)
	if got := r.take(); !slices.Equal(got, []string{"f1", "f2"}) {
		t.Errorf("follow: %v", got)
	}
	media.send(0)
	waitCalls(h, "player", 1)
	clk.Advance(50 * time.Millisecond)
	if got := r.take(); !slices.Equal(got, []string{"p"}) {
		t.Errorf("player: %v", got)
	}
	h.Stop()
	for _, e := range []*events{audio, media, follow} {
		for _, ctx := range e.ctxs {
			<-ctx.Done()
		}
	}
	h.On(config.Trigger{Kind: config.TriggerAudio}, r.listener("late"))
	if len(audio.opens) != 1 {
		t.Errorf("a source opened after Stop")
	}
}

func TestStopDropsAPendingFire(t *testing.T) {
	clk := clock.NewFake(t0)
	audio := &events{}
	r := &recorder{}
	h := New(audio, nil, nil, clk, r.post)
	h.On(config.Trigger{Kind: config.TriggerAudio}, r.listener("a"))
	// No media and no follower: these never fire, and do not fail.
	h.On(config.Trigger{Kind: config.TriggerPlayer}, r.listener("p"))
	h.On(config.Trigger{Kind: config.TriggerFollow, Argv: config.Argv{"x"}}, r.listener("f"))
	audio.send(0)
	waitCalls(h, "audio", 1)
	h.Stop()
	clk.Advance(time.Second)
	if got := r.take(); len(got) != 0 {
		t.Errorf("fired after Stop: %v", got)
	}
}

func TestInterval(t *testing.T) {
	clk := clock.NewFake(t0)
	r := &recorder{}
	h := New(nil, nil, nil, clk, r.post)
	h.On(config.Trigger{Kind: config.TriggerInterval, Seconds: 10}, r.listener("a"))
	h.On(config.Trigger{Kind: config.TriggerInterval, Seconds: 10}, r.listener("b"))
	h.On(config.Trigger{Kind: config.TriggerInterval, Seconds: 0.5}, r.listener("c"))
	clk.Advance(9999 * time.Millisecond)
	// The first fire is after one period, not at the start.
	if got := r.take(); len(got) != 19 || got[0] != "c" {
		t.Errorf("before 10 s: %v", got)
	}
	clk.Advance(time.Millisecond)
	if got := r.take(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("at 10 s: %v", got)
	}
	clk.Advance(20 * time.Second)
	if got := r.take(); len(got) != 4+40 {
		t.Errorf("at 30 s: %d fires", len(got))
	}
	h.Stop()
	clk.Advance(time.Minute)
	if got := r.take(); len(got) != 0 || clk.Pending() != 0 {
		t.Errorf("after Stop: %v, %d timers", got, clk.Pending())
	}
}
