package core

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/state"
)

// work counts the goroutines that run and those of them that are
// parked, as the engine does for Settle.
type work struct {
	mu           sync.Mutex
	cond         *sync.Cond
	busy, parked int
}

func newWork() *work {
	w := &work{}
	w.cond = sync.NewCond(&w.mu)
	return w
}

func (w *work) add(n, p int) {
	w.mu.Lock()
	w.busy += n
	w.parked += p
	w.cond.Broadcast()
	w.mu.Unlock()
}

func (w *work) goFn(f func()) {
	w.add(1, 0)
	go func() {
		defer w.add(-1, 0)
		f()
	}()
}

func (w *work) park() func() {
	w.add(0, 1)
	var once sync.Once
	return func() { once.Do(func() { w.add(0, -1) }) }
}

// settle waits until all work is parked.
func (w *work) settle() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for w.busy != w.parked {
		w.cond.Wait()
	}
}

func (w *work) counts() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.busy, w.parked
}

// waitBusy waits until n goroutines run.
func (w *work) waitBusy(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for w.busy < n {
		w.cond.Wait()
	}
}

// fn is an Action from a function.
type fn func(ctx context.Context, args []string) Result

func (f fn) Do(ctx context.Context, _ Exec, args []string) Result { return f(ctx, args) }

// blocker is an action that tells when it starts and waits for a
// release. Its first argument is its code.
type blocker struct {
	started chan string
	release chan struct{}
}

func newBlocker() *blocker {
	return &blocker{started: make(chan string, 16), release: make(chan struct{})}
}

func (b *blocker) Do(ctx context.Context, _ Exec, args []string) Result {
	b.started <- strings.Join(args, " ")
	select {
	case <-b.release:
	case <-ctx.Done():
		return Result{Code: 99, Stderr: "cancelled"}
	}
	code := 0
	if len(args) > 0 && args[0] != "0" {
		code = int(args[0][0] - '0')
	}
	return Result{Code: code}
}

func executor(w *work, clk clock.Clock, actions map[string]Action) *Executor {
	return &Executor{
		Lookup: func(name string) (Action, bool) { a, ok := actions[name]; return a, ok },
		Go:     w.goFn,
		Clock:  clk,
		Park:   w.park,
	}
}

// Two actions that block run at the same time, and the work counts
// both: the engine does not run actions one after the other.
func TestActionsRunConcurrently(t *testing.T) {
	w := newWork()
	b := newBlocker()
	x := executor(w, clock.NewFake(t0), map[string]Action{"block": b})
	results := make(chan Result, 2)
	for _, arg := range []string{"a", "b"} {
		w.goFn(func() {
			results <- x.Run(context.Background(), ActionRef{Name: "block", Args: []string{"0", arg}}, nil)
		})
	}
	got := []string{<-b.started, <-b.started}
	slices.Sort(got)
	if !slices.Equal(got, []string{"0 a", "0 b"}) {
		t.Fatalf("started %v", got)
	}
	if busy, _ := w.counts(); busy != 2 {
		t.Errorf("busy %d while two actions run, want 2", busy)
	}
	close(b.release)
	for range 2 {
		if r := <-results; r.Code != 0 || r.Name != "block 0 b" && r.Name != "block 0 a" {
			t.Errorf("result %+v", r)
		}
	}
	w.settle()
	if busy, parked := w.counts(); busy != 0 || parked != 0 {
		t.Errorf("busy %d parked %d at the end", busy, parked)
	}
}

// all runs its steps at the same time; its code is the first non-zero
// code in the order of the steps, and a failure does not cancel the
// others.
func TestAllRunsStepsInParallel(t *testing.T) {
	w := newWork()
	b := newBlocker()
	failed := fn(func(_ context.Context, args []string) Result { return Result{Code: 2, Stderr: "no"} })
	x := executor(w, nil, map[string]Action{"block": b, "fail": failed})
	ref := ActionRef{Name: All, Steps: []ActionRef{
		{Name: "block", Args: []string{"0", "first"}},
		{Name: "block", Args: []string{"3", "second"}},
		{Name: "fail"},
	}}
	done := make(chan Result)
	go func() { done <- x.Run(context.Background(), ref, nil) }()
	<-b.started
	<-b.started
	// Both blocking steps run now, and the failed step ended: no step
	// cancels the others.
	close(b.release)
	r := <-done
	if r.Code != 3 || r.Name != All || len(r.Children) != 3 {
		t.Fatalf("result %+v", r)
	}
	codes := []int{r.Children[0].Code, r.Children[1].Code, r.Children[2].Code}
	if !slices.Equal(codes, []int{0, 3, 2}) {
		t.Errorf("codes %v, want [0 3 2] (99 is a cancel)", codes)
	}
	f := Failures(r)
	if len(f) != 2 || f[0].Join() != "all[1] block 3 second" || f[1].Join() != "all[2] fail" {
		t.Errorf("failures %+v", f)
	}
}

// then stops at the first failure: the later steps are Skipped and do
// not run.
func TestThenStopsAtTheFirstFailure(t *testing.T) {
	var ran []string
	var mu sync.Mutex
	step := func(code int) Action {
		return fn(func(_ context.Context, args []string) Result {
			mu.Lock()
			ran = append(ran, args[0])
			mu.Unlock()
			return Result{Code: code}
		})
	}
	x := executor(newWork(), nil, map[string]Action{"ok": step(0), "fail": step(4)})
	r := x.Run(context.Background(), ActionRef{Name: Then, Steps: []ActionRef{
		{Name: "ok", Args: []string{"1"}},
		{Name: "fail", Args: []string{"2"}},
		{Name: "ok", Args: []string{"3"}},
		{Name: All, Steps: []ActionRef{{Name: "ok", Args: []string{"4"}}}},
	}}, nil)
	if r.Code != 4 || len(r.Children) != 4 {
		t.Fatalf("result %+v", r)
	}
	if !slices.Equal(ran, []string{"1", "2"}) {
		t.Errorf("ran %v", ran)
	}
	if r.Children[1].Skipped || !r.Children[2].Skipped || !r.Children[3].Skipped {
		t.Errorf("children %+v", r.Children)
	}
	if r.Children[2].Name != "ok 3" || r.Children[3].Name != All {
		t.Errorf("names %q %q", r.Children[2].Name, r.Children[3].Name)
	}
	if f := Failures(r); len(f) != 1 || f[0].Join() != "then[1] fail 2" {
		t.Errorf("failures %+v", f)
	}
}

// then checks ctx between its steps.
func TestThenStopsWhenCtxEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stopper := fn(func(context.Context, []string) Result { cancel(); return Result{} })
	x := executor(newWork(), nil, map[string]Action{"stop": stopper})
	r := x.Run(ctx, ActionRef{Name: Then, Steps: []ActionRef{{Name: "stop"}, {Name: "stop"}}}, nil)
	if r.Code == 0 || !r.Children[1].Skipped {
		t.Errorf("result %+v", r)
	}
}

// An unknown action fails as a command that is not there.
func TestUnknownAction(t *testing.T) {
	x := executor(newWork(), nil, nil)
	r := x.Run(context.Background(), ActionRef{Name: "denon.input", Args: []string{"SAT/CBL"}}, nil)
	if r.Code != 127 || r.Name != "denon.input SAT/CBL" || r.Stderr != "no action denon.input" || !r.Missing {
		t.Errorf("result %+v", r)
	}
}

// notifyClock is a fake clock that tells when a timer is set.
type notifyClock struct {
	*clock.Fake
	added chan struct{}
}

func newClock() notifyClock { return notifyClock{clock.NewFake(t0), make(chan struct{}, 8)} }

func (c notifyClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	t := c.Fake.AfterFunc(d, f)
	c.added <- struct{}{}
	return t
}

// fakeSource is a source state that the test sets, with watchers that
// run at once, as the loop would run them.
type fakeSource struct {
	added    chan struct{}
	mu       sync.Mutex
	has      bool
	now      state.State
	watchers map[int]func(state.State)
	next     int
}

func (f *fakeSource) watch(_ SourceRef, _ time.Duration, fn func(state.State)) func() {
	f.mu.Lock()
	if f.watchers == nil {
		f.watchers = map[int]func(state.State){}
	}
	id := f.next
	f.next++
	f.watchers[id] = fn
	has, now := f.has, f.now
	f.mu.Unlock()
	if has {
		fn(now)
	}
	if f.added != nil {
		f.added <- struct{}{}
	}
	return func() {
		f.mu.Lock()
		delete(f.watchers, id)
		f.mu.Unlock()
	}
}

func (f *fakeSource) set(s state.State) {
	f.mu.Lock()
	f.has, f.now = true, s
	var ws []func(state.State)
	for _, w := range f.watchers {
		ws = append(ws, w)
	}
	f.mu.Unlock()
	for _, w := range ws {
		w(s)
	}
}

func (f *fakeSource) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.watchers)
}

// A wait ends at a change of the source. While it waits, it is parked,
// so a settle does not wait for it.
func TestWaitEndsOnASourceChange(t *testing.T) {
	w := newWork()
	src := &fakeSource{added: make(chan struct{}, 1)}
	x := executor(w, clock.NewFake(t0), nil)
	x.Watch = src.watch
	src.set(state.New("off"))
	done := make(chan Result, 1)
	ref := ActionRef{Name: WaitFor, Wait: Wait{Source: SourceRef{Name: "cec.power", Args: []string{"tv"}}, State: "on"}}
	w.goFn(func() { done <- x.Run(context.Background(), ref, nil) })
	w.waitBusy(1)
	<-src.added
	w.settle() // does not hang: the wait is parked
	src.set(state.New("standby"))
	select {
	case r := <-done:
		t.Fatalf("ended on standby: %+v", r)
	default:
	}
	src.set(state.New("on"))
	r := <-done
	if r.Code != 0 || r.Name != "wait cec.power tv on" || r.State == nil || r.State.Name != "on" {
		t.Errorf("result %+v", r)
	}
	w.settle()
	if busy, parked := w.counts(); busy != 0 || parked != 0 {
		t.Errorf("busy %d parked %d", busy, parked)
	}
	if src.count() != 0 {
		t.Errorf("%d watchers left", src.count())
	}
}

// A wait with a state that is there already ends at once.
func TestWaitForTheStateNow(t *testing.T) {
	src := &fakeSource{}
	src.set(state.New("on"))
	x := executor(newWork(), nil, nil)
	x.Watch = src.watch
	s, err := x.Wait(context.Background(), SourceRef{Name: "p"}, func(s state.State) bool { return s.Name == "on" })
	if err != nil || s.Name != "on" {
		t.Errorf("%v %v", s, err)
	}
}

// A wait with a timeout fails at the end of the time, on the clock.
func TestWaitTimesOut(t *testing.T) {
	w := newWork()
	clk := newClock()
	src := &fakeSource{added: make(chan struct{}, 1)}
	x := executor(w, clk, nil)
	x.Watch = src.watch
	done := make(chan Result, 1)
	ref := ActionRef{Name: WaitFor, Wait: Wait{Source: SourceRef{Name: "p"}, State: "on", Timeout: 30 * time.Second}}
	w.goFn(func() { done <- x.Run(context.Background(), ref, nil) })
	<-clk.added
	w.settle()
	clk.Advance(29 * time.Second)
	w.settle()
	select {
	case r := <-done:
		t.Fatalf("ended early: %+v", r)
	default:
	}
	clk.Advance(time.Second)
	// The timer unparks the wait: a settle now waits for its end.
	w.settle()
	r := <-done
	if r.Code != 1 || r.Stderr != "timed out after 30 s waiting for p" {
		t.Errorf("result %+v", r)
	}
}

// A wait with no timeout waits forever, and ends with ctx.
func TestWaitHasNoTimeoutUnlessSet(t *testing.T) {
	w := newWork()
	clk := newClock()
	src := &fakeSource{added: make(chan struct{}, 1)}
	x := executor(w, clk, nil)
	x.Watch = src.watch
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Result, 1)
	w.goFn(func() {
		done <- x.Run(ctx, ActionRef{Name: WaitFor, Wait: Wait{Source: SourceRef{Name: "p"}, State: "on"}}, nil)
	})
	<-src.added
	if clk.Pending() != 0 {
		t.Errorf("%d timers for a wait with no timeout", clk.Pending())
	}
	clk.Advance(24 * time.Hour)
	w.settle()
	cancel()
	if r := <-done; r.Code != 1 {
		t.Errorf("result %+v", r)
	}
	w.settle()
}

// A delay waits on the clock, parked.
func TestWaitDelay(t *testing.T) {
	w := newWork()
	clk := newClock()
	x := executor(w, clk, nil)
	done := make(chan Result, 1)
	w.goFn(func() {
		done <- x.Run(context.Background(), ActionRef{Name: WaitFor, Wait: Wait{Delay: 2 * time.Second}}, nil)
	})
	<-clk.added
	w.settle()
	clk.Advance(2 * time.Second)
	w.settle()
	if r := <-done; r.Code != 0 || r.Name != "wait 2s" {
		t.Errorf("result %+v", r)
	}
}

func TestVarsFill(t *testing.T) {
	got := Vars{"step": "5", "direction": "{step}+"}.Fill([]string{"position", "{direction}", "x{step}"})
	if !slices.Equal(got, []string{"position", "5+", "x5"}) {
		t.Errorf("got %v", got)
	}
	args := []string{"a"}
	if got := Vars(nil).Fill(args); &got[0] != &args[0] {
		t.Error("no vars must give the args as they are")
	}
}

func TestSourceRefKey(t *testing.T) {
	a := SourceRef{Name: "exec", Args: []string{"a b"}}
	b := SourceRef{Name: "exec", Args: []string{"a", "b"}}
	if a.Key() == b.Key() || a.Key() != (SourceRef{Name: "exec", Args: []string{"a b"}}).Key() {
		t.Error("keys")
	}
	if a.String() != "exec 'a b'" {
		t.Errorf("string %q", a.String())
	}
}

// A wait inside a composite action is parked with its parents, so a
// settle does not hang while it waits; and a settle after the change
// returns only when the composed result is handled.
func TestNestedWaitLetsSettleReturn(t *testing.T) {
	waitOn := ActionRef{Name: WaitFor, Wait: Wait{Source: SourceRef{Name: "p"}, State: "on"}}
	ok := ActionRef{Name: "ok"}
	shapes := map[string]ActionRef{
		"all[wait, exec]": {Name: All, Steps: []ActionRef{waitOn, ok}},
		"then[all[wait]]": {Name: Then, Steps: []ActionRef{{Name: All, Steps: []ActionRef{waitOn}}, ok}},
		"all[all[wait]]":  {Name: All, Steps: []ActionRef{{Name: All, Steps: []ActionRef{waitOn}}}},
	}
	for name, ref := range shapes {
		t.Run(name, func(t *testing.T) {
			w := newWork()
			src := &fakeSource{added: make(chan struct{}, 1)}
			x := executor(w, clock.NewFake(t0), map[string]Action{
				"ok": fn(func(context.Context, []string) Result { return Result{} }),
			})
			x.Watch = src.watch
			var mu sync.Mutex
			handled := false
			var got Result
			w.goFn(func() {
				r := x.Run(context.Background(), ref, nil)
				mu.Lock()
				handled, got = true, r
				mu.Unlock()
			})
			<-src.added
			w.settle() // must not hang
			mu.Lock()
			if handled {
				t.Error("handled before the state came")
			}
			mu.Unlock()
			src.set(state.New("on"))
			w.settle()
			mu.Lock()
			defer mu.Unlock()
			if !handled || got.Code != 0 {
				t.Errorf("after the settle: handled %v, %+v", handled, got)
			}
			if busy, parked := w.counts(); busy != 0 || parked != 0 {
				t.Errorf("busy %d parked %d", busy, parked)
			}
		})
	}
}

// A wait with a timeout and a delay start their timer before they park.
// A test that settles moves the clock at once after the park: a timer
// started after the park would start too late, and end too late.
func TestTheTimerStartsBeforeThePark(t *testing.T) {
	for _, c := range []struct {
		name string
		wait Wait
	}{
		{"timeout", Wait{Source: SourceRef{Name: "p"}, State: "on", Timeout: 30 * time.Second}},
		{"delay", Wait{Delay: 30 * time.Second}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWork()
			clk := clock.NewFake(t0)
			x := executor(w, clk, nil)
			x.Watch = (&fakeSource{}).watch
			pending := make(chan int, 1)
			x.Park = func() func() {
				pending <- clk.Pending()
				return w.park()
			}
			done := make(chan Result, 1)
			w.goFn(func() { done <- x.Run(context.Background(), ActionRef{Name: WaitFor, Wait: c.wait}, nil) })
			if n := <-pending; n != 1 {
				t.Fatalf("%d timers at the park, want 1", n)
			}
			w.settle()
			clk.Advance(30 * time.Second)
			w.settle()
			<-done
		})
	}
}
