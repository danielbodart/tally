// Package engine decides what each key and dial shows and what it does.
// It knows nothing of the hardware: it sends views to a Surface and gets
// input events. One loop goroutine owns all state; commands run in their
// own goroutines and post their results back. Port of src/engine.ts and
// src/coalesce.ts.
package engine

import (
	"context"
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/triggers"
	"github.com/danielbodart/tally/internal/view"
)

// WarnFor is how long the failure face shows, in milliseconds.
const WarnFor = 1500

// tickEvery is the redraw period of a playing now-playing panel.
const tickEvery = time.Second

// Surface shows views. Its methods never block: it keeps the newest view
// of each key and panel and draws it when it can.
type Surface interface {
	DrawKey(i int, k view.Key)
	DrawPanel(i int, p view.Panel)
}

// ArtCache gives album covers as data URIs.
type ArtCache interface {
	// Peek gives a cover in memory. ok is false when there is none (also
	// for a URL that failed).
	Peek(url string) (uri string, ok bool)
	// Get loads a cover in the background and calls done with its URI, or
	// "" if it failed. done may be called from any goroutine: the engine
	// posts it to its loop.
	Get(url string, done func(uri string))
}

// Deps is everything the engine uses. Surface, Runner and Clock are
// needed. Without Media, the "media" status runs playerctl and busctl.
// Without Fade, an ATEM key stays offline. Without Art, no cover shows.
// Without Triggers, nothing refreshes a status but a press.
type Deps struct {
	Surface Surface
	Runner  provider.Runner
	Media   provider.Media
	// Fade gives the fade to black of an ATEM host. It connects by itself.
	Fade     func(host string) provider.Fade
	Art      ArtCache
	Triggers triggers.Hub
	Clock    clock.Clock
	// Log writes one line to the log.
	Log func(string)
}

// Engine runs the controls of one config.
type Engine struct {
	cfg *config.Config
	d   Deps

	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	queue   []func()
	wake    chan struct{}
	started bool
	stopped bool // no more posts are taken
	done    chan struct{}

	// busy counts the work that will post: queued items and running
	// command goroutines. parked counts those of them that a test holds.
	// Tests wait for busy == parked.
	busy, parked int
	quiet        *sync.Cond

	keys  [config.KeyCount]control
	dials [config.DialCount]*dialControl
}

type control interface {
	draw()
	press()
	stop()
}

// New makes an engine. It draws nothing until Start.
func New(cfg *config.Config, d Deps) *Engine {
	if d.Log == nil {
		d.Log = func(string) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{cfg: cfg, d: d, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: make(chan struct{})}
	e.quiet = sync.NewCond(&e.mu)
	for i, k := range cfg.Keys {
		switch k := k.(type) {
		case *config.CommandKey:
			e.keys[i] = newCommandKey(e, i, k)
		case *config.MediaKey:
			e.keys[i] = newMediaKey(e, i, k)
		case *config.AtemKey:
			e.keys[i] = newAtemKey(e, i, k)
		}
	}
	for i, dl := range cfg.Dials {
		if dl != nil {
			e.dials[i] = newDialControl(e, i, dl)
		}
	}
	return e
}

// Start draws every key and panel, runs each status once and subscribes
// the refresh triggers. It returns at once; the work runs on the loop.
func (e *Engine) Start() {
	e.mu.Lock()
	if e.started || e.stopped {
		e.mu.Unlock()
		return
	}
	e.started = true
	e.mu.Unlock()
	go e.loop()
	e.post(e.start)
}

// Feed gives the engine an input event. It never blocks and is safe from
// any goroutine.
func (e *Engine) Feed(ev input.Event) { e.post(func() { e.input(ev) }) }

// Stop stops the timers and closes the ATEM connections. It waits for the
// loop to end. Commands that still run are not killed; their results are
// dropped.
func (e *Engine) Stop() {
	e.mu.Lock()
	started := e.started
	e.mu.Unlock()
	if !started {
		e.mu.Lock()
		e.stopped = true
		e.mu.Unlock()
		e.stopControls()
		return
	}
	e.post(func() {
		e.stopControls()
		e.mu.Lock()
		e.stopped = true
		e.busy -= len(e.queue)
		e.queue = nil
		e.quiet.Broadcast()
		e.mu.Unlock()
	})
	<-e.done
}

func (e *Engine) stopControls() {
	e.cancel()
	for _, d := range e.dials {
		if d != nil {
			d.stop()
		}
	}
	for _, k := range e.keys {
		if k != nil {
			k.stop()
		}
	}
}

// post queues f for the loop. It never blocks. After Stop it drops f.
func (e *Engine) post(f func()) {
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return
	}
	e.queue = append(e.queue, f)
	e.busy++
	e.mu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) loop() {
	defer close(e.done)
	for range e.wake {
		for {
			e.mu.Lock()
			if e.stopped {
				e.mu.Unlock()
				return
			}
			if len(e.queue) == 0 {
				e.mu.Unlock()
				break
			}
			f := e.queue[0]
			e.queue[0] = nil
			e.queue = e.queue[1:]
			e.mu.Unlock()
			f()
			e.addBusy(-1)
		}
	}
}

func (e *Engine) addBusy(n int) {
	e.mu.Lock()
	e.busy += n
	e.quiet.Broadcast()
	e.mu.Unlock()
}

// spawn runs work in its own goroutine and posts the function it gives
// back to the loop.
func (e *Engine) spawn(work func() func()) {
	e.addBusy(1)
	go func() {
		defer e.addBusy(-1)
		if f := work(); f != nil {
			e.post(f)
		}
	}()
}

// run runs a command and gives its result to then, on the loop.
func (e *Engine) run(argv []string, then func(provider.Result)) {
	e.spawn(func() func() {
		r := e.d.Runner.Run(argv)
		return func() { then(r) }
	})
}

// after calls f on the loop after d.
func (e *Engine) after(d time.Duration, f func()) clock.Timer {
	return e.d.Clock.AfterFunc(d, func() { e.post(f) })
}

func (e *Engine) log(msg string) { e.d.Log(msg) }

func (e *Engine) start() {
	for i, k := range e.keys {
		if k == nil {
			e.d.Surface.DrawKey(i, view.Key{Kind: view.KeyBlank})
			continue
		}
		k.draw()
		switch k := k.(type) {
		case *atemKey:
			k.start()
		case *commandKey:
			e.follow(k.refresh, k.k.Status, k.k.Refresh)
		case *mediaKey:
			e.follow(k.refresh, k.k.Status, k.k.Refresh)
		}
	}
	for i, d := range e.dials {
		if d == nil {
			e.d.Surface.DrawPanel(i, view.Panel{Kind: view.PanelBlank, Last: i == config.DialCount-1})
			continue
		}
		d.draw()
		e.follow(d.refresh, d.d.Status, d.d.Refresh)
	}
}

// follow runs a status once now, and again on each of its triggers.
func (e *Engine) follow(refresh *serial, s config.Status, ts []config.Trigger) {
	if !s.IsSet() {
		return
	}
	refresh.run(nil)
	if e.d.Triggers == nil {
		return
	}
	for _, t := range ts {
		e.d.Triggers.On(t, func() { e.post(func() { refresh.run(nil) }) })
	}
}

// input acts on key down, dial down, dial turn and a strip tap (the press
// of the dial below it). It ignores the rest, as the TS did.
func (e *Engine) input(ev input.Event) {
	switch ev.Kind {
	case input.KeyDown:
		if ev.Index >= 0 && ev.Index < len(e.keys) && e.keys[ev.Index] != nil {
			e.keys[ev.Index].press()
		}
	case input.DialDown, input.StripTap:
		if ev.Index >= 0 && ev.Index < len(e.dials) && e.dials[ev.Index] != nil {
			e.dials[ev.Index].press()
		}
	case input.DialTurn:
		if ev.Index >= 0 && ev.Index < len(e.dials) && e.dials[ev.Index] != nil {
			e.dials[ev.Index].turns.add(ev.Ticks)
		}
	}
}
