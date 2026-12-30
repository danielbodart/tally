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

// tickEvery is the redraw period of a playing now-playing panel.
const tickEvery = time.Second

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

	keys  [config.KeyCount]control
	dials [config.DialCount]*dialControl

	// look is what the deck shows outside the configuration mode; base
	// is the look of the config without the saved overrides.
	look, base config.Look
	// keyViews and panelViews are the newest views of the controls. The
	// configuration mode draws over them; they show again when it ends.
	keyViews   [config.KeyCount]view.Key
	panelViews [config.DialCount]view.Panel
	// holds is the state of each dial's push, for the chord.
	holds [config.DialCount]hold
	// mode is the configuration mode, or nil.
	mode *mode
	// sleep is the state of the sleep with its source.
	sleep sleep
	// blink is the shared clock of the blinking keys.
	blink blinker
	// gest is the state of the gestures of each key.
	gest [config.KeyCount]keyGesture
	// waits are the waiting rings of the keys.
	waits [config.KeyCount]keyBusy
	// strip is the view over the strip: see strip.go.
	strip stripState
	// failed are the keys that show a failure mark: see failed.go.
	failed []*commandKey
	// pages are the pages and the controls of each: see pages.go. keys
	// and dials are the controls of the page that shows.
	pages pages
	// bright is the built-in brightness: see brightness.go.
	bright brightness
	// ctl is the controls of the strip: see stripctl.go. big is the big
	// view of a dial: see big.go.
	ctl stripCtl
	nav navState
	big bigState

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

type control interface {
	draw()
	// start begins to follow the control's state: its status and its
	// triggers.
	start()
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
	e.look, e.base = cfg.Look(), cfg.Look()
	if d.Base != nil {
		e.base = *d.Base
	}
	e.quiet = sync.NewCond(&e.mu)
	e.initHost()
	e.initPages()
	e.initStrip()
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
		// A stop in the configuration mode keeps the session's values.
		e.leave(true, "stop")
		// A change of the brightness that waits to be saved.
		e.saveNow()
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
	e.strip.gen++
	if e.strip.timer != nil {
		e.strip.timer.Stop()
	}
	e.stopSources()
	e.stopStrip()
	e.big.gen++
	if e.big.timer != nil {
		e.big.timer.Stop()
	}
	e.stopGestures(false)
	e.stopBusy()
	e.blink.gen++
	if e.blink.timer != nil {
		e.blink.timer.Stop()
		e.blink.timer = nil
	}
	if e.mode != nil {
		e.mode.stop()
	}
	for _, d := range e.pages.dials {
		d.stop()
	}
	for _, k := range e.pages.keys {
		k.stop()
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

// park counts a goroutine that waits for a change from outside, so
// Settle does not wait for it. unpark takes the count back.
func (e *Engine) park() (unpark func()) {
	e.mu.Lock()
	e.parked++
	e.quiet.Broadcast()
	e.mu.Unlock()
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

// after calls f on the loop after d.
func (e *Engine) after(d time.Duration, f func()) clock.Timer {
	return e.d.Clock.AfterFunc(d, func() { e.post(f) })
}

func (e *Engine) log(msg string) { e.d.Log(msg) }

func (e *Engine) start() {
	e.mount()
	e.followOverlays()
	e.drawAll()
	for _, k := range e.pages.keys {
		k.start()
	}
	for _, d := range e.pages.dials {
		d.start()
	}
	e.startStrip()
	e.startSleep()
	e.followPages()
}

// drawAll draws every key and panel from the state of its control.
func (e *Engine) drawAll() {
	for i, k := range e.keys {
		if k == nil {
			e.drawKey(i, view.Key{Kind: view.KeyBlank})
			continue
		}
		k.draw()
	}
	for i, d := range e.dials {
		if d == nil {
			e.drawPanel(i, view.Panel{Kind: view.PanelBlank, Last: i == config.DialCount-1})
			continue
		}
		d.draw()
	}
	if e.mode != nil || e.strip.on || e.big.on || e.shownControls() != nil {
		e.drawStrip()
	}
}

// drawKey keeps the view of a control's key and shows it. A face gets
// the key area of the look that shows; the test pattern of the
// configuration mode replaces every key.
func (e *Engine) drawKey(i int, k view.Key) {
	e.keyViews[i] = k
	e.showKey(i)
}

func (e *Engine) showKey(i int) {
	k := e.withBusy(i, e.withHold(i, e.blinkTone(e.keyViews[i])))
	area, pattern := e.look.KeyArea, false
	if e.mode != nil {
		var l config.Look
		l, pattern = e.mode.shown()
		area = l.KeyArea
	}
	switch {
	case pattern:
		k = view.Key{Kind: view.KeyCalibration, Area: area}
	case k.Kind == view.KeyFace:
		k.Area = area
	}
	e.d.Surface.DrawKey(i, k)
	e.syncBlink()
}

// drawPanel keeps the view of a dial's panel and shows it, unless the
// configuration mode shows.
func (e *Engine) drawPanel(i int, p view.Panel) {
	e.panelViews[i] = p
	switch {
	case e.ctl.slide.on && e.mode == nil && !e.strip.on:
		// The panel may be a part of the slide: the next frame shows it.
		e.drawStrip()
	case e.panelShows(i):
		e.d.Surface.DrawPanel(i, p)
	case e.big.on && e.big.dial == i:
		e.drawStrip()
	}
}

// input acts on key down (key up for a key with a gesture: see
// gesture.go), dial down (dial up for the chord dials), dial turn and a
// strip tap (the press of the dial below it). In the
// configuration mode all input goes to the mode. While the deck sleeps,
// and for a short time after a wake by the deck, input does nothing:
// see sleep.go.
func (e *Engine) input(ev input.Event) {
	if ev.Kind == input.Lost {
		e.holds = [config.DialCount]hold{}
		e.sleep.forget()
		e.stopGestures(false)
		e.hideStrip()
		e.closeBig(false)
		if e.mode != nil {
			e.leave(true, "the deck is gone")
		}
		return
	}
	if (ev.Kind == input.KeyDown || ev.Kind == input.KeyUp) && e.orphanRelease(ev.Index, ev.Kind == input.KeyDown) {
		return
	}
	if e.swallow(ev) {
		return
	}
	e.clearFailures(ev.Kind)
	if e.stripInput(stripKind(ev.Kind)) {
		if ev.Kind == input.DialDown && isChordDial(ev.Index) {
			// The push closed the strip view. It can still be the first
			// push of the chord.
			e.chord(ev.Index, true)
			e.holds[ev.Index].quiet = true
		}
		return
	}
	if e.mode != nil {
		e.mode.touch()
	}
	if e.mode == nil && e.big.on {
		switch {
		case ev.Kind == input.StripTap:
			// A tap closes the big view, and does nothing else.
			e.closeBig(false)
			return
		case (ev.Kind == input.DialDown || ev.Kind == input.DialTurn) && ev.Index != e.big.dial:
			e.closeBig(false)
		}
	}
	switch ev.Kind {
	case input.KeyDown, input.KeyUp:
		if ev.Index < 0 || ev.Index >= len(e.keys) {
			return
		}
		if e.mode != nil {
			e.mode.key(ev.Kind == input.KeyDown)
			return
		}
		e.keyInput(ev.Index, ev.Kind == input.KeyDown)
	case input.DialDown, input.DialUp:
		if ev.Index < 0 || ev.Index >= len(e.dials) {
			return
		}
		if isChordDial(ev.Index) {
			e.chord(ev.Index, ev.Kind == input.DialDown)
			return
		}
		if ev.Kind == input.DialDown {
			e.press(ev.Index)
		}
	case input.StripTap:
		if e.stripTapsControls(ev.X) {
			e.tapControls(ev.X)
			return
		}
		if ev.Index >= 0 && ev.Index < len(e.dials) {
			e.press(ev.Index)
		}
	case input.DialTurn:
		if ev.Index < 0 || ev.Index >= len(e.dials) {
			return
		}
		if e.mode != nil {
			e.mode.turn(ev.Index, ev.Ticks)
			return
		}
		if e.navTurn(ev.Index, ev.Ticks) {
			return
		}
		if e.dials[ev.Index] != nil {
			e.dials[ev.Index].turn(ev.Ticks)
		}
	}
}

// press is the press of a dial: its command, or in the configuration
// mode the mode's action.
func (e *Engine) press(i int) {
	if e.mode != nil {
		e.mode.press(i)
		return
	}
	if e.navPress(i) {
		return
	}
	if e.dials[i] != nil {
		e.dials[i].press()
	}
}
