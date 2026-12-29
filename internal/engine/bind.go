package engine

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/status"
)

// The bindings: a slot's status is an open source. The engine opens a
// source at its first binding and closes it at the stop. Bindings with
// the same source and the same args share ONE open source: each emit
// runs the hooks of all of its slots and its watchers, on the loop, and
// a refresh (after a press of any of them) runs it once for all. So the
// Speakers and Headset keys, which both show deck-output-status, both
// draw after a press of either.
//
// A refresh list binds triggers to a binding: a topic, an interval
// (core: a ticker on the engine's clock, first fire after one period,
// no debounce), or a follow command (the command module's follow
// source, one for each different command).

// binding is one open source and the slots and watchers that it feeds.
type binding struct {
	ref      core.SourceRef
	h        core.Handle
	has      bool
	now      state.State
	slots    []slotHook
	watchers map[int]func(state.State)
	next     int
	// triggers are the triggers that refresh the binding, so that two
	// slots with the same trigger refresh it once.
	triggers map[string]bool
}

// slotHook is what a slot does with its source: take a state, and take
// the result of an observation for its failure log.
type slotHook struct {
	state  func(state.State)
	report func(core.Result)
}

// refreshAll refreshes each binding once, also when it is in the list
// more than once: slots that share a source run it once.
func refreshAll(bs ...*binding) {
	seen := map[*binding]bool{}
	for _, b := range bs {
		if b != nil && !seen[b] {
			seen[b] = true
			b.refresh(nil)
		}
	}
}

// refresh observes the source again. done (it may be nil) runs after
// the emit.
func (b *binding) refresh(done func()) {
	if b == nil || b.h == nil {
		if done != nil {
			done()
		}
		return
	}
	b.h.Refresh(done)
}

// open gives the binding of a key, and opens its source the first time.
// An unknown source logs once and never emits.
func (e *Engine) open(key string, ref core.SourceRef) *binding {
	if b := e.bindings[key]; b != nil {
		return b
	}
	b := &binding{ref: ref, watchers: map[int]func(state.State){}, triggers: map[string]bool{}}
	e.bindings[key] = b
	src := e.sources[ref.Name]
	if src == nil {
		e.log(ref.String() + ": no source " + ref.Name)
		return b
	}
	// TODO(step 4): a shared source logs its failure once, with the
	// source's name, not once for each slot (decided). The log text
	// changes then; until then each slot logs as before.
	env := core.Env{Ctx: e.ctx, Clock: e.d.Clock, Log: e.d.Log, Args: ref.Args,
		Report: func(r core.Result) {
			e.post(func() {
				for _, s := range b.slots {
					if s.report != nil {
						s.report(r)
					}
				}
			})
		}}
	b.h = src.Open(env, func(s state.State) { e.post(func() { e.emitted(b, s) }) })
	return b
}

// emitted takes a new state of a source: its slots, then its watchers.
func (e *Engine) emitted(b *binding, s state.State) {
	b.has, b.now = true, s
	for _, h := range b.slots {
		h.state(s)
	}
	ids := make([]int, 0, len(b.watchers))
	for id := range b.watchers {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if w := b.watchers[id]; w != nil {
			w(s)
		}
	}
}

// watch calls fn with the state of a source now, if it has one, and at
// each change, until stop.
func (e *Engine) watch(ref core.SourceRef, fn func(state.State)) (stop func()) {
	return e.addWatcher(ref, fn, true)
}

// addWatcher adds a watcher to a source. With now, it gets the state of
// the source now, if it has one.
func (e *Engine) addWatcher(ref core.SourceRef, fn func(state.State), now bool) (stop func()) {
	b := e.open(ref.Key(), ref)
	id := b.next
	b.next++
	b.watchers[id] = fn
	if now && b.has {
		fn(b.now)
	}
	return func() { delete(b.watchers, id) }
}

// bindStatus binds a slot to its status: it opens the source (which
// runs it once now), and subscribes the triggers of the refresh list.
// A slot with no status has no binding: nil.
func (e *Engine) bindStatus(s config.Status, ts []config.Trigger, hook slotHook) *binding {
	if !s.IsSet() {
		return nil
	}
	ref := statusRef(s)
	b := e.open(ref.Key(), ref)
	b.slots = append(b.slots, hook)
	e.subscribe(b, ts)
	return b
}

// statusRef gives the source of a status: the command module's exec
// source for an argv, or the built-in media source.
func statusRef(s config.Status) core.SourceRef {
	if s.Media {
		return core.SourceRef{Name: mediaSource}
	}
	return core.SourceRef{Name: core.ExecSource, Args: s.Argv}
}

// subscribe makes each trigger of a refresh list refresh the binding,
// once for each different trigger.
func (e *Engine) subscribe(b *binding, ts []config.Trigger) {
	if e.d.PressOnly {
		return
	}
	for _, t := range ts {
		id := t.Topic + "\x00" + strconv.FormatFloat(t.Seconds, 'g', -1, 64) + "\x00" + strings.Join(t.Follow, "\x00")
		if b.triggers[id] {
			continue
		}
		b.triggers[id] = true
		switch {
		case t.Topic != "":
			e.listen(t.Topic, func() { b.refresh(nil) })
		case t.Follow != nil:
			// Each new line runs the status; the last line before this
			// binding does not.
			e.addWatcher(core.SourceRef{Name: core.FollowSource, Args: t.Follow}, func(state.State) { b.refresh(nil) }, false)
		default:
			d := time.Duration(t.Seconds * float64(time.Second))
			e.tickers = append(e.tickers, clock.Every(e.d.Clock, d, func() { e.post(func() { b.refresh(nil) }) }))
		}
	}
}

// topic is a named topic: its listeners, and the debounce of the module
// that fires it.
type topic struct {
	d         *core.Debounce
	listeners []func()
}

func (e *Engine) topicOf(name string) *topic {
	t := e.topics[name]
	if t == nil {
		t = &topic{}
		e.topics[name] = t
	}
	return t
}

// addTopic gives the fire of a module's topic: fires in a burst merge
// into one run of the listeners, core.TopicDebounce after the last.
func (e *Engine) addTopic(name string) func() {
	t := e.topicOf(name)
	if t.d == nil {
		t.d = core.NewDebounce(e.d.Clock, core.TopicDebounce, func() { e.post(func() { e.fire(name) }) })
	}
	return t.d.Call
}

// listen adds a listener to a topic. It runs on the loop.
func (e *Engine) listen(name string, fn func()) {
	t := e.topicOf(name)
	t.listeners = append(t.listeners, fn)
}

// fire runs the listeners of a topic now. It drops a debounced fire
// that waits: the listeners run now, after the events of that fire.
func (e *Engine) fire(name string) {
	t := e.topics[name]
	if t == nil {
		return
	}
	if t.d != nil {
		t.d.Cancel()
	}
	for _, fn := range append([]func(){}, t.listeners...) {
		fn()
	}
}

// stopSources stops the tickers and the debounces of the topics, closes
// the open sources and stops the modules.
func (e *Engine) stopSources() {
	for _, t := range e.tickers {
		t.Stop()
	}
	e.tickers = nil
	for _, t := range e.topics {
		if t.d != nil {
			t.d.Stop()
		}
	}
	for _, b := range e.bindings {
		if b.h != nil {
			b.h.Close()
		}
	}
	for i := len(e.unmount) - 1; i >= 0; i-- {
		e.unmount[i]()
	}
	e.unmount = nil
}

// mediaSource is the name of the built-in "media" status.
//
// TODO(step 4): the media module gives it.
const mediaSource = "media"

// media is the built-in "media" status: MPRIS with Deps.Media, else
// playerctl and busctl through the exec action.
type media struct{ e *Engine }

func (m media) Open(env core.Env, emit func(state.State)) core.Handle {
	e := m.e
	name := core.Show(status.MediaShow(e.d.Media))
	h := &serialHandle{}
	h.s = core.NewSerial(func(done func()) {
		e.spawn(func() func() {
			r := status.Media(e.ctx, execRunner{e}, e.d.Media)
			return func() {
				env.Report(core.Result{Name: name, Code: r.Code, Stderr: r.Stderr})
				emit(core.TextState(r.Stdout))
				e.post(done)
			}
		})
	})
	h.s.Run(nil)
	return h
}

type serialHandle struct{ s *core.Serial }

func (h *serialHandle) Refresh(done func()) { h.s.Run(done) }
func (h *serialHandle) Close()              {}

// execRunner runs the commands of the playerctl "media" status with the
// exec action.
type execRunner struct{ e *Engine }

func (r execRunner) Run(argv []string) provider.Result {
	res := r.e.exec.Run(context.Background(), core.ExecRef(argv), nil)
	return provider.Result{Code: res.Code, Stdout: core.TextOf(res.State), Stderr: res.Stderr}
}
