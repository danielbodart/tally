// Package triggers tells a control when to run its status again: on audio
// events, on player changes, on an interval, or on a line of a follow
// command. A source is shared by every control that follows it, and its
// events are debounced by 50 ms. Port of src/triggers.ts.
//
// The sources themselves (package provider) send one event at each
// (re)start or (re)connect, and start again after a failure with a
// Backoff. So at daemon start every listener of a source fires once more,
// about 50 ms after the source starts: "whatever changed while it was
// not running".
package triggers

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
)

// Debounce is the quiet time after the last event of a burst before the
// listeners run.
const Debounce = 50 // milliseconds

// Hub subscribes listeners to triggers.
type Hub interface {
	// On calls fn when the trigger fires. fn runs through the post
	// function given to New.
	On(t config.Trigger, fn func())
	// Stop ends every source and timer. No listener runs after it.
	Stop()
}

// New gives a Hub over the sources. A nil source never fires. post runs
// a listener; it must not block. It can be the engine's inbox, or a
// plain call when the listeners post to their own loop.
//
// A source starts at the first On for it: audio and player are each one
// shared source, a follow command is one source for each different
// command, and each interval is its own timer. The first fire of an
// interval is after one period.
func New(a provider.AudioEvents, m provider.Media, f provider.Follower, clk clock.Clock, post func(func())) Hub {
	ctx, cancel := context.WithCancel(context.Background())
	return &hub{audio: a, media: m, follow: f, clk: clk, post: post, ctx: ctx, cancel: cancel,
		sources: map[string]*source{}}
}

type hub struct {
	audio  provider.AudioEvents
	media  provider.Media
	follow provider.Follower
	clk    clock.Clock
	post   func(func())
	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	stopped   bool
	sources   map[string]*source
	intervals []*repeat
}

func (h *hub) On(t config.Trigger, fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return
	}
	switch t.Kind {
	case config.TriggerAudio:
		if h.audio != nil {
			h.source("audio", func(ctx context.Context) <-chan struct{} { return h.audio.Changes(ctx) }).add(fn)
		}
	case config.TriggerPlayer:
		if h.media != nil {
			h.source("player", func(ctx context.Context) <-chan struct{} { return h.media.Changes(ctx) }).add(fn)
		}
	case config.TriggerFollow:
		if h.follow != nil {
			argv := append([]string(nil), t.Argv...)
			id := "follow\x00" + strings.Join(argv, "\x00")
			h.source(id, func(ctx context.Context) <-chan struct{} { return h.follow.Lines(ctx, argv) }).add(fn)
		}
	case config.TriggerInterval:
		d := time.Duration(t.Seconds * float64(time.Second))
		h.intervals = append(h.intervals, every(h.clk, d, func() { h.run(fn) }))
	}
}

// run posts a listener unless the hub stopped.
func (h *hub) run(fn func()) {
	h.mu.Lock()
	stopped := h.stopped
	h.mu.Unlock()
	if !stopped {
		h.post(fn)
	}
}

// source gives the shared source of an id, and starts it the first time.
// The caller holds mu.
func (h *hub) source(id string, open func(context.Context) <-chan struct{}) *source {
	s := h.sources[id]
	if s == nil {
		s = &source{h: h}
		s.d = newDebouncer(h.clk, Debounce*time.Millisecond, s.fire)
		h.sources[id] = s
		ch := open(h.ctx)
		go func() {
			for range ch {
				s.d.call()
			}
		}()
	}
	return s
}

func (h *hub) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return
	}
	h.stopped = true
	h.cancel()
	for _, s := range h.sources {
		s.d.stop()
	}
	for _, r := range h.intervals {
		r.stop()
	}
}

// source is one shared event source and its listeners.
type source struct {
	h         *hub
	d         *debouncer
	listeners []func() // guarded by h.mu
}

func (s *source) add(fn func()) { s.listeners = append(s.listeners, fn) }

func (s *source) fire() {
	s.h.mu.Lock()
	if s.h.stopped {
		s.h.mu.Unlock()
		return
	}
	ls := append([]func(){}, s.listeners...)
	s.h.mu.Unlock()
	for _, l := range ls {
		s.h.post(l)
	}
}

// debouncer calls fn once, a window after the last of a burst of calls.
type debouncer struct {
	clk    clock.Clock
	window time.Duration
	fn     func()

	mu      sync.Mutex
	timer   clock.Timer
	gen     int
	calls   int // for tests: the calls so far
	stopped bool
}

func newDebouncer(clk clock.Clock, window time.Duration, fn func()) *debouncer {
	return &debouncer{clk: clk, window: window, fn: fn}
}

// call starts the window again.
func (d *debouncer) call() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	if d.stopped {
		return
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	d.gen++
	g := d.gen
	d.timer = d.clk.AfterFunc(d.window, func() {
		d.mu.Lock()
		if g != d.gen || d.stopped {
			d.mu.Unlock()
			return
		}
		d.timer = nil
		d.mu.Unlock()
		d.fn()
	})
}

func (d *debouncer) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
	}
}

// repeat calls a function every period, as setInterval does: at start +
// period, start + 2 periods, and so on.
type repeat struct {
	mu      sync.Mutex
	timer   clock.Timer
	stopped bool
}

func every(clk clock.Clock, period time.Duration, f func()) *repeat {
	r := &repeat{}
	var tick func()
	tick = func() {
		r.mu.Lock()
		if r.stopped {
			r.mu.Unlock()
			return
		}
		r.timer = clk.AfterFunc(period, tick)
		r.mu.Unlock()
		f()
	}
	r.timer = clk.AfterFunc(period, tick)
	return r
}

func (r *repeat) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	r.timer.Stop()
}

// Backoff is the wait before a source starts again after it ended: 1 s
// at first, then twice the last wait, up to 30 s. A run of more than 30 s
// takes the wait back to 1 s. The zero Backoff is ready to use.
type Backoff struct {
	next time.Duration
}

// The limits of Backoff.
const (
	BackoffFirst = time.Second
	BackoffMax   = 30 * time.Second
)

// Next gives the wait after a run of the length given.
func (b *Backoff) Next(ran time.Duration) time.Duration {
	if b.next == 0 || ran > BackoffMax {
		b.next = BackoffFirst
	}
	w := b.next
	b.next = min(2*b.next, BackoffMax)
	return w
}
