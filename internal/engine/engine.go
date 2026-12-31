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

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// WarnFor is how long the failure face shows, in milliseconds.
const WarnFor = module.FailFor / time.Millisecond

// Surface shows views. Its methods never block: it keeps the newest view
// of each key and panel and draws it when it can.
type Surface interface {
	DrawKey(i int, k view.Key)
	DrawPanel(i int, p view.Panel)
	// DrawStrip draws all the panels of the strip as one frame: they
	// change together on the deck. See view.Frame.
	DrawStrip(f view.Frame)
	// SetLayout draws every view again with another layout.
	SetLayout(l theme.Layout)
	// SetBrightness sets the brightness of the deck, in percent.
	SetBrightness(percent int)
	// SetAsleep turns the deck off, or on again with the brightness of
	// SetBrightness. A brightness set while asleep shows at the wake.
	SetAsleep(asleep bool)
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

// Deps is everything the engine uses. Surface and Clock are needed.
// Modules give the sources, actions and topics by name. Without Art, no
// image shows.
type Deps struct {
	Surface Surface
	// Players are the players of the surfaces of the config, by name. A
	// surface with no player does nothing.
	Players map[string]Player
	// Modules are the modules of the wiring. The engine mounts those
	// that the config uses, at the start.
	Modules *module.Registry
	Art     ArtCache
	Clock   clock.Clock
	// Log writes one line to the log.
	Log func(string)
	// Base is the look of the config before the saved overrides: the
	// values that the configuration mode resets to. nil is the look of
	// the config.
	Base *config.Look
	// Save keeps the look when the configuration mode ends. It runs on
	// the loop, so it must be quick. nil saves nothing.
	Save func(config.Look) error
	// PressOnly binds no refresh trigger: no topic, interval or follow
	// command. Only a press runs a status again. `tally render
	// --config-mode` uses it.
	PressOnly bool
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

	// look is the look now. The configuration mode of the deck and the
	// brightness change it.
	look config.Look
	// keys are the keys of the config, on every page: see key.go.
	keys []*keyModel
	// failed are the keys that show a failure mark: see failed.go.
	failed []*keyModel
	// work is the work queue: see work.go.
	work work
	// live is the live source: see live.go.
	live *live
	// deck is the Stream Deck: see deck.go.
	deck *deck
	// players are the surfaces with pages: see player.go.
	players []*player

	// The parts of the modules: see host.go and bind.go.
	exec  *core.Executor
	lanes *core.Lanes
	// amu guards actions: the executor reads them off the loop.
	amu      sync.Mutex
	actions  map[string]core.Action
	sources  map[string]core.Source
	topics   map[string]*topic
	bindings map[string]*binding
	tickers  []*clock.Ticker
	// polls are the polls of the pending waits, by id.
	polls    map[int]*clock.Ticker
	nextPoll int
	// unmount are the stops of the mounted modules.
	unmount  []func()
	overlays map[string][]module.Overlay
	guards   map[string][]module.Guard
}

// New makes an engine. It draws nothing until Start.
func New(cfg *config.Config, d Deps) *Engine {
	if d.Log == nil {
		d.Log = func(string) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{cfg: cfg, d: d, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: make(chan struct{})}
	e.look = cfg.Look()
	e.quiet = sync.NewCond(&e.mu)
	e.initHost()
	e.initKeys()
	e.live = newLive(e)
	e.work.e = e
	e.deck = newDeck(e)
	e.newPlayers()
	e.actions[core.SurfaceFind] = findAction{e}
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
func (e *Engine) Feed(ev input.Event) { e.post(func() { e.deck.input(ev) }) }

// FeedPlayer gives the engine an event of the player of a surface: a
// PlayerConnected, a PlayerLost, a module.Touch, a module.Key or a
// module.Tilt. It never blocks and is safe from any goroutine.
func (e *Engine) FeedPlayer(name string, ev any) {
	e.post(func() {
		for _, p := range e.players {
			if p.cfg.Name == name {
				p.input(ev)
			}
		}
	})
}

// Stop stops the timers, closes the sources and stops the modules. In the
// configuration mode it saves the edited values first. It waits for the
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
		e.deck.save()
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

// Settle waits until the engine has no work left: no queued item and no
// running command. `tally render --config-mode` uses it between inputs.
func (e *Engine) Settle() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.busy != e.parked {
		e.quiet.Wait()
	}
}

func (e *Engine) stopControls() {
	e.cancel()
	for _, p := range e.players {
		// Before the modules: an app releases what it holds.
		p.stop()
	}
	e.stopSources()
	e.deck.stop()
	for _, k := range e.keys {
		k.stop()
	}
	e.work.drop()
}

// post queues f for the loop. It never blocks. After Stop it drops f.
func (e *Engine) post(f func()) { e.enqueue(f, false) }

// enqueue is post. With parked, it also counts the caller as parked, in
// the same step: between two steps, Settle would not wait for f.
func (e *Engine) enqueue(f func(), parked bool) {
	e.mu.Lock()
	if parked {
		e.parked++
	}
	if e.stopped {
		e.quiet.Broadcast()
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

// park counts a goroutine that waits for a change from outside, so
// Settle does not wait for it. unpark takes the count back.
func (e *Engine) park() (unpark func()) {
	e.mu.Lock()
	e.parked++
	e.quiet.Broadcast()
	e.mu.Unlock()
	return e.unparker()
}

// postParked is post and then park, in one step.
func (e *Engine) postParked(f func(unpark func())) (unpark func()) {
	unpark = e.unparker()
	e.enqueue(func() { f(unpark) }, true)
	return unpark
}

func (e *Engine) unparker() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Lock()
			e.parked--
			e.quiet.Broadcast()
			e.mu.Unlock()
		})
	}
}

// do runs an action and gives its result to then, on the loop.
func (e *Engine) do(ref core.ActionRef, then func(core.Result)) { e.doVars(ref, nil, then) }

// logFailures logs a failed action: see module.Failures.
func (e *Engine) logFailures(what string, r core.Result) {
	for _, l := range module.Failures(what, r) {
		e.log(l)
	}
}

// doVars runs an action with vars and gives its result to then, on the
// loop.
func (e *Engine) doVars(ref core.ActionRef, vars core.Vars, then func(core.Result)) {
	e.spawn(func() func() {
		r := e.exec.Run(e.ctx, ref, vars)
		if then == nil {
			return nil
		}
		return func() { then(r) }
	})
}

// now gives the time of the engine's clock.
func (e *Engine) now() time.Time { return e.d.Clock.Now() }

// after calls f on the loop after d.
func (e *Engine) after(d time.Duration, f func()) clock.Timer {
	return e.d.Clock.AfterFunc(d, func() { e.post(f) })
}

func (e *Engine) log(msg string) { e.d.Log(msg) }

func (e *Engine) start() {
	e.mount()
	e.followOverlays()
	for _, k := range e.keys {
		k.start()
	}
	e.live.start()
	e.deck.start()
	for _, p := range e.players {
		p.start()
	}
}

// onLoop runs f on the loop and waits for it. It is false when ctx
// ended first: the engine stopped.
func (e *Engine) onLoop(ctx context.Context, f func()) bool {
	done := make(chan struct{})
	e.post(func() {
		f()
		close(done)
	})
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}
