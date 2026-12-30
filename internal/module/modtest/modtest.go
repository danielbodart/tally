// Package modtest is a fake module.Host for the unit tests of a module.
// It has a loop goroutine as the engine has, a busy count for Settle,
// a fake clock, and records of what the module asked: logs, fires,
// warns, refreshes, aims, overlays and guards.
package modtest

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// Host is a fake module.Host. Make it with New.
type Host struct {
	clk    *clock.Fake
	timers *counting
	ctx    context.Context
	cancel context.CancelFunc
	exec   *core.Executor
	lanes  *core.Lanes

	mu           sync.Mutex
	cond         *sync.Cond
	queue        []func()
	wake         chan struct{}
	busy, parked int
	stopped      bool
	actions      map[string]core.Action
	logs         []string

	// The loop owns the rest.
	sources   map[string]core.Source
	open      map[string]*opened
	topics    map[string][]*func()
	fires     []string
	warns     []string
	refreshes []string
	redraws   []string
	followers map[string][]string
	aims      []Aim
	overlays  map[string][]module.Overlay
	guards    map[string][]module.Guard
	stops     []func()
}

// Aim is a call of Host.Aim.
type Aim struct {
	Dial   string
	Target float64
}

type opened struct {
	h        core.Handle
	has      bool
	now      state.State
	watchers map[int]func(state.State)
	next     int
	reports  []core.Result
}

var _ module.Host = (*Host)(nil)

// New gives a Host on a fake clock that starts at t0. Close it at the
// end of the test.
func New(t0 time.Time) *Host {
	ctx, cancel := context.WithCancel(context.Background())
	fake := clock.NewFake(t0)
	h := &Host{clk: fake, timers: &counting{Fake: fake}, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1),
		actions: map[string]core.Action{}, sources: map[string]core.Source{}, open: map[string]*opened{},
		topics: map[string][]*func(){}, followers: map[string][]string{}, overlays: map[string][]module.Overlay{}, guards: map[string][]module.Guard{}}
	h.cond = sync.NewCond(&h.mu)
	h.lanes = core.NewLanes(h.Park)
	h.exec = &core.Executor{
		Lookup: func(name string) (core.Action, bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			a, ok := h.actions[name]
			return a, ok
		},
		Go: func(f func()) {
			h.add(1)
			go func() {
				defer h.add(-1)
				f()
			}()
		},
		Clock: h.timers,
		Park:  h.Park,
		// The watch of a wait refreshes the source once when it starts,
		// as the engine does. The topics and the poll of a wait are the
		// engine's; a module test refreshes by itself.
		Watch: func(ref core.SourceRef, _ time.Duration, fn func(state.State)) func() {
			var stop func()
			var mu sync.Mutex
			stopped := false
			h.Post(func() {
				mu.Lock()
				defer mu.Unlock()
				if !stopped {
					stop = h.Watch(ref, fn)
					if o := h.open[ref.Key()]; o != nil && o.h != nil {
						o.h.Refresh(nil)
					}
				}
			})
			return func() {
				h.Post(func() {
					mu.Lock()
					defer mu.Unlock()
					stopped = true
					if stop != nil {
						stop()
					}
				})
			}
		},
	}
	go h.loop()
	return h
}

// Mount mounts a module on the loop, and settles.
func (h *Host) Mount(m module.Module, parsed any) {
	h.OnLoop(func() {
		if stop := m.Mount(h, parsed); stop != nil {
			h.stops = append(h.stops, stop)
		}
	})
}

// Close runs the stops of the mounted modules, closes the open sources
// and ends the loop.
func (h *Host) Close() {
	h.OnLoop(func() {
		for _, s := range h.stops {
			s()
		}
		for _, o := range h.open {
			if o.h != nil {
				o.h.Close()
			}
		}
	})
	h.cancel()
	h.mu.Lock()
	h.stopped = true
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// FakeClock is the clock of the host.
func (h *Host) FakeClock() *clock.Fake { return h.clk }

// Advance moves the clock and settles.
func (h *Host) Advance(d time.Duration) {
	h.clk.Advance(d)
	h.Settle()
}

// OnLoop runs f on the loop, and settles.
func (h *Host) OnLoop(f func()) {
	h.Post(f)
	h.Settle()
}

// Settle waits until the host has no work but parked work. An action
// that a test runs with Run counts as work, so that its parked sleeps
// balance.
func (h *Host) Settle() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for h.busy != h.parked {
		h.cond.Wait()
	}
}

// Park counts the caller as parked, as a held fake command or a wait
// does, so Settle does not wait for it. unpark takes the count back.
func (h *Host) Park() (unpark func()) {
	h.mu.Lock()
	h.parked++
	h.cond.Broadcast()
	h.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			h.parked--
			h.cond.Broadcast()
			h.mu.Unlock()
		})
	}
}

func (h *Host) add(n int) {
	h.mu.Lock()
	h.busy += n
	h.cond.Broadcast()
	h.mu.Unlock()
}

func (h *Host) loop() {
	for range h.wake {
		for {
			h.mu.Lock()
			if h.stopped {
				h.busy -= len(h.queue)
				h.queue = nil
				h.cond.Broadcast()
				h.mu.Unlock()
				return
			}
			if len(h.queue) == 0 {
				h.mu.Unlock()
				break
			}
			f := h.queue[0]
			h.queue = h.queue[1:]
			h.mu.Unlock()
			f()
			h.add(-1)
		}
	}
}

// Clock gives the fake clock. Each timer that is set on it counts: see
// TimersSet.
func (h *Host) Clock() clock.Clock { return h.timers }

// TimersSet gives the number of timers set on the clock so far. A test
// waits for it to grow, to know that a goroutine set its timer.
func (h *Host) TimersSet() int {
	h.timers.mu.Lock()
	defer h.timers.mu.Unlock()
	return h.timers.n
}

// counting is a fake clock that counts the timers that are set.
type counting struct {
	*clock.Fake
	mu sync.Mutex
	n  int
}

func (c *counting) AfterFunc(d time.Duration, f func()) clock.Timer {
	t := c.Fake.AfterFunc(d, f)
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return t
}

func (h *Host) Log(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, msg)
}

// Logs gives the log lines and forgets them.
func (h *Host) Logs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.logs
	h.logs = nil
	return out
}

func (h *Host) Post(f func()) {
	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		return
	}
	h.queue = append(h.queue, f)
	h.busy++
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Sleep waits on the fake clock, parked, as the engine's does.
func (h *Host) Sleep(ctx context.Context, d time.Duration) bool {
	return core.SleepParked(ctx, h.timers, h.Park, d)
}

func (h *Host) Spawn(work func(ctx context.Context) func()) {
	h.add(1)
	go func() {
		defer h.add(-1)
		if f := work(h.ctx); f != nil {
			h.Post(f)
		}
	}()
}

func (h *Host) After(d time.Duration, f func()) clock.Timer {
	return h.timers.AfterFunc(d, func() { h.Post(f) })
}

func (h *Host) Source(name string, s core.Source) { h.sources[name] = s }

func (h *Host) Action(name string, a core.Action) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.actions[name] = a
}

// Topic gives a fire that records the topic, with no debounce: the
// engine's tests cover the debounce.
func (h *Host) Topic(name string) func() {
	return func() { h.Post(func() { h.Fire(name) }) }
}

// Listen adds a listener to a topic, on the loop, until stop.
func (h *Host) Listen(topic string, fn func()) (stop func()) {
	l := &fn
	h.topics[topic] = append(h.topics[topic], l)
	return func() {
		ls := h.topics[topic]
		for i, x := range ls {
			if x == l {
				h.topics[topic] = append(ls[:i:i], ls[i+1:]...)
				return
			}
		}
	}
}

func (h *Host) Overlay(slot string, o module.Overlay) {
	h.overlays[slot] = append(h.overlays[slot], o)
}

func (h *Host) Guard(slot string, g module.Guard) { h.guards[slot] = append(h.guards[slot], g) }

// Overlays gives the overlays of a slot. Call it on the loop.
func (h *Host) Overlays(slot string) []module.Overlay { return h.overlays[slot] }

// Guards gives the guards of a slot. Call it on the loop.
func (h *Host) Guards(slot string) []module.Guard { return h.guards[slot] }

// HasSource tells if a module gave a source of this name. Call it on
// the loop.
func (h *Host) HasSource(name string) bool { _, ok := h.sources[name]; return ok }

func (h *Host) Watch(ref core.SourceRef, fn func(state.State)) func() {
	o := h.openSource(ref)
	id := o.next
	o.next++
	o.watchers[id] = fn
	if o.has {
		fn(o.now)
	}
	return func() { delete(o.watchers, id) }
}

func (h *Host) openSource(ref core.SourceRef) *opened {
	if o := h.open[ref.Key()]; o != nil {
		return o
	}
	o := &opened{watchers: map[int]func(state.State){}}
	h.open[ref.Key()] = o
	s := h.sources[ref.Name]
	if s == nil {
		h.Log("no source " + ref.Name)
		return o
	}
	env := core.Env{Ctx: h.ctx, Clock: h.timers, Log: h.Log, Args: ref.Args,
		Report: func(r core.Result) { h.Post(func() { o.reports = append(o.reports, r) }) }}
	o.h = s.Open(env, func(st state.State) {
		h.Post(func() {
			o.has, o.now = true, st
			ids := make([]int, 0, len(o.watchers))
			for id := range o.watchers {
				ids = append(ids, id)
			}
			sort.Ints(ids)
			for _, id := range ids {
				if w := o.watchers[id]; w != nil {
					w(st)
				}
			}
		})
	})
	return o
}

// Reports gives the reports of an open source and forgets them. Call
// it on the loop.
func (h *Host) Reports(ref core.SourceRef) []core.Result {
	o := h.open[ref.Key()]
	if o == nil {
		return nil
	}
	out := o.reports
	o.reports = nil
	return out
}

// RefreshSource refreshes an open source. Call it on the loop.
func (h *Host) RefreshSource(ref core.SourceRef, done func()) {
	o := h.open[ref.Key()]
	if o == nil || o.h == nil {
		if done != nil {
			done()
		}
		return
	}
	o.h.Refresh(done)
}

// CloseSource closes an open source. Call it on the loop.
func (h *Host) CloseSource(ref core.SourceRef) {
	if o := h.open[ref.Key()]; o != nil {
		if o.h != nil {
			o.h.Close()
		}
		delete(h.open, ref.Key())
	}
}

func (h *Host) Get(ref core.SourceRef) (state.State, bool) {
	o := h.open[ref.Key()]
	if o == nil || !o.has {
		return state.State{}, false
	}
	return o.now, true
}

func (h *Host) Do(ref core.ActionRef, then func(core.Result)) {
	h.Spawn(func(ctx context.Context) func() {
		r := h.exec.Run(ctx, ref, nil)
		if then == nil {
			return nil
		}
		return func() { then(r) }
	})
}

// Run runs an action from the test goroutine and gives its result.
// It counts as work while it runs.
func (h *Host) Run(ref core.ActionRef) core.Result {
	h.add(1)
	defer h.add(-1)
	return h.exec.Run(h.ctx, ref, nil)
}

// DoNoted runs an action as Do does, and gives note what its leaf
// tells by core.Sent and core.Checking.
func (h *Host) DoNoted(ref core.ActionRef, note core.Note, then func(core.Result)) {
	h.Spawn(func(ctx context.Context) func() {
		r := h.exec.Run(core.WithNote(ctx, note), ref, nil)
		return func() { then(r) }
	})
}

func (h *Host) Fire(topic string) {
	h.fires = append(h.fires, topic)
	for _, fn := range append([]*func(){}, h.topics[topic]...) {
		(*fn)()
	}
}

// Fires gives the topics that fired, in order, and forgets them. Call
// it on the loop.
func (h *Host) Fires() []string {
	out := h.fires
	h.fires = nil
	return out
}

func (h *Host) Aim(dial string, target float64) { h.aims = append(h.aims, Aim{dial, target}) }

// Aims gives the calls of Aim and forgets them. Call it on the loop.
func (h *Host) Aims() []Aim {
	out := h.aims
	h.aims = nil
	return out
}

func (h *Host) Refresh(slots ...string) { h.refreshes = append(h.refreshes, slots...) }

// Refreshes gives the slots that Refresh got, in order, and forgets
// them. Call it on the loop.
func (h *Host) Refreshes() []string {
	out := h.refreshes
	h.refreshes = nil
	return out
}

// SetFollowers sets what Followers gives for a topic. Call it on the
// loop, or before the mount.
func (h *Host) SetFollowers(topic string, slots ...string) { h.followers[topic] = slots }

func (h *Host) Followers(topic string) []string { return append([]string(nil), h.followers[topic]...) }

func (h *Host) Redraw(slot string) { h.redraws = append(h.redraws, slot) }

// Redraws gives the slots that Redraw got, in order, and forgets them.
// Call it on the loop.
func (h *Host) Redraws() []string {
	out := h.redraws
	h.redraws = nil
	return out
}

func (h *Host) Warn(slot string) { h.warns = append(h.warns, slot) }

// Warns gives the slots that Warn got, and forgets them. Call it on the
// loop.
func (h *Host) Warns() []string {
	out := h.warns
	h.warns = nil
	return out
}

func (h *Host) DeviceLane(device string) *core.Lane { return h.lanes.Device(device) }
