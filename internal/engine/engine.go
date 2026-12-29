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
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/theme"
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
// Modules give the sources, actions and topics: the command module
// gives the commands, the media module the "media" source. Without
// Fade, an ATEM key stays offline. Without Art, no image shows.
type Deps struct {
	Surface Surface
	// Modules are the modules of the wiring. The engine mounts those
	// that the config uses, at the start.
	Modules *module.Registry
	// Fade gives the fade to black of an ATEM host. It connects by itself.
	//
	// TODO(step 7): the atem module.
	Fade  func(host string) provider.Fade
	Art   ArtCache
	Clock clock.Clock
	// Log writes one line to the log.
	Log func(string)
	// Base is the look of the config before the saved overrides: the
	// values that the configuration mode resets to. nil is the look of
	// the config.
	Base *config.Look
	// Save keeps the look when the configuration mode ends. It runs on
	// the loop, so it must be quick. nil saves nothing.
	Save func(config.Look) error
	// Mute sets the mute of the default input, for the headset's mic
	// switch. nil cannot.
	//
	// TODO(step 8): the headset module uses the audio module's action.
	Mute provider.SourceMute
	// Player pauses and plays the active media player, for the output
	// key's pauseMedia. nil cannot.
	//
	// TODO(step 8): the headset module uses the media module's actions.
	Player provider.Player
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
	// hs is the state of the headset.
	hs headsetState
	// rec tells if a program records, for the keys with "recording".
	rec provider.Recording
	// inputs are the inputs of the sound server, for the keys with
	// "needs".
	inputs provider.Inputs
	// gest is the state of the gestures of each key.
	gest [config.KeyCount]keyGesture
	// waits are the waiting rings of the keys.
	waits [config.KeyCount]keyBusy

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
	// start begins to follow the control's state: its status triggers,
	// or the ATEM.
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
	for i, k := range cfg.Keys {
		switch k := k.(type) {
		case *config.CommandKey:
			c := newCommandKey(e, i, k)
			e.keys[i] = c
			switch k.Headset.Role {
			case config.HeadsetOutput:
				e.hs.output = c
			case config.HeadsetMic:
				e.hs.mic = c
			}
		case *config.AtemKey:
			e.keys[i] = newAtemKey(e, i, k)
		case *config.CameraKey:
			e.keys[i] = newCameraKey(e, i, k)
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

// Recording tells the engine if a program records. It never blocks and
// is safe from any goroutine.
func (e *Engine) Recording(r provider.Recording) {
	e.post(func() {
		if r == e.rec {
			return
		}
		e.rec = r
		for _, k := range e.keys {
			if c, ok := k.(*commandKey); ok && c.k.Recording {
				c.draw()
			}
		}
	})
}

// Inputs tells the engine the inputs of the sound server. It never
// blocks and is safe from any goroutine.
func (e *Engine) Inputs(in provider.Inputs) {
	e.post(func() {
		if in.Equal(e.inputs) {
			return
		}
		was := make(map[int]bool)
		for i, k := range e.keys {
			if c, ok := k.(*commandKey); ok && len(c.k.Needs) > 0 {
				was[i] = e.missing(c.k)
			}
		}
		e.inputs = in
		for i, k := range e.keys {
			c, ok := k.(*commandKey)
			if !ok || len(c.k.Needs) == 0 {
				continue
			}
			now := e.missing(c.k)
			switch {
			case now && !was[i]:
				e.log(e.keyName(i) + ": the input " + c.k.Needs[in.Default] + " is not there; the key shows NO MIC")
			case !now && was[i]:
				e.log(e.keyName(i) + ": no input is missing; the key shows its status")
			}
			c.draw()
		}
	})
}

// missing tells if the input that a key needs for the default input is
// not there. While the inputs are not known, nothing is missing.
func (e *Engine) missing(k *config.CommandKey) bool {
	if !e.inputs.Known {
		return false
	}
	need, ok := k.Needs[e.inputs.Default]
	return ok && !e.inputs.Has(need)
}

// Feed gives the engine an input event. It never blocks and is safe from
// any goroutine.
func (e *Engine) Feed(ev input.Event) { e.post(func() { e.input(ev) }) }

// Stop stops the timers and closes the ATEM connections. In the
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
	e.stopSources()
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

// run runs a command (the exec action) and gives its result to then, on
// the loop.
func (e *Engine) run(argv []string, then func(core.Result)) {
	e.do(core.ExecRef(argv), then)
}

// do runs an action and gives its result to then, on the loop.
func (e *Engine) do(ref core.ActionRef, then func(core.Result)) { e.doVars(ref, nil, then) }

// logFailures logs a failed action: one line for each failed leaf, with
// its path in a composite action ("key 3 press all[1]: ..."). A single
// command logs as "key 3 press: <command> exited 1: <stderr>".
func (e *Engine) logFailures(what string, r core.Result) {
	fs := core.Failures(r)
	if len(fs) == 0 {
		e.log(failure(what, r))
		return
	}
	for _, f := range fs {
		w := what
		if f.Path != "" {
			w += " " + f.Path
		}
		e.log(failure(w, f.Result))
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
	e.drawAll()
	e.startHeadset()
	for _, k := range e.keys {
		if k != nil {
			k.start()
		}
	}
	for _, d := range e.dials {
		if d != nil {
			d.start()
		}
	}
	e.startSleep()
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
	if e.mode == nil {
		e.d.Surface.DrawPanel(i, p)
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
	if e.mode != nil {
		e.mode.touch()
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
		if e.dials[ev.Index] != nil {
			e.dials[ev.Index].turns.Add(ev.Ticks)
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
	if e.dials[i] != nil {
		e.dials[i].press()
	}
}
