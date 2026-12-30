package engine

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The bindings: a slot's status is an open source. The engine opens a
// source at its first binding and closes it at the stop. Bindings with
// the same source and the same args share ONE open source: each emit
// runs the hooks of all of its slots and its watchers, on the loop, and
// a refresh (after a press of any of them) runs it once for all. So the
// Speakers and Headset keys, which both show deck-output-status, both
// draw after a press of either. A failed observation logs once for the
// source, with the source's name, not once for each slot.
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
	slots    []func(state.State)
	watchers map[int]func(state.State)
	// rep logs the failures of the source.
	rep  failureLog
	next int
	// triggers are the triggers that refresh the binding, so that two
	// slots with the same trigger refresh it once.
	triggers map[string]bool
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
	if slot, ok := strings.CutPrefix(ref.Name, module.KeySourcePrefix); ok {
		// The source of a key: the key emits it (feedKeySource). A key
		// that has a state already gives it now, so a late watch (an
		// if, a wait) does not wait for the next change.
		for _, k := range e.deck.pages.keys {
			if k.name == slot && k.has {
				b.has, b.now = true, k.keyState()
			}
		}
		return b
	}
	src := e.sources[ref.Name]
	if src == nil {
		e.log(ref.String() + ": no source " + ref.Name)
		return b
	}
	env := core.Env{Ctx: e.ctx, Clock: e.d.Clock, Log: e.d.Log, Args: ref.Args,
		Report: func(r core.Result) { e.post(func() { b.rep.result(e.log, "status", r) }) }}
	b.h = src.Open(env, func(s state.State) { e.post(func() { e.emitted(b, s) }) })
	return b
}

// emitted takes a new state of a source: its slots, then its watchers.
func (e *Engine) emitted(b *binding, s state.State) {
	b.has, b.now = true, s
	for _, h := range b.slots {
		h(s)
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

// watchWait is the watch of a pending wait. A source that runs only at
// the open and at a refresh does not observe again by itself, so while
// the wait is pending the binding refreshes: once now (the wait starts
// after the steps before it), on the natural topics of the source
// (core.Topical), and every `every` if it is more than 0. The refreshes
// are work; the wait itself stays parked.
func (e *Engine) watchWait(ref core.SourceRef, every time.Duration, fn func(state.State)) (stop func()) {
	b := e.open(ref.Key(), ref)
	stops := []func(){e.addWatcher(ref, fn, true)}
	refresh := func() { b.refresh(nil) }
	if t, ok := e.sources[ref.Name].(core.Topical); ok && !e.d.PressOnly {
		for _, name := range t.Topics(ref.Args) {
			stops = append(stops, e.listen(name, refresh))
		}
	}
	if every > 0 && !e.d.PressOnly {
		id := e.nextPoll
		e.nextPoll++
		e.polls[id] = clock.Every(e.d.Clock, every, func() { e.post(refresh) })
		stops = append(stops, func() {
			if t := e.polls[id]; t != nil {
				t.Stop()
				delete(e.polls, id)
			}
		})
	}
	b.refresh(nil)
	return func() {
		for _, s := range stops {
			s()
		}
	}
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
func (e *Engine) bindStatus(s config.Status, ts []config.Trigger, hook func(state.State)) *binding {
	if !s.IsSet() {
		return nil
	}
	ref := s.SourceRef
	var b *binding
	if s.First != nil {
		b = e.openFirst(s)
	} else {
		b = e.open(ref.Key(), ref)
	}
	b.slots = append(b.slots, hook)
	e.subscribe(b, ts)
	return b
}

// openFirst gives the binding of a First status, and opens it the first
// time: a binding over the bindings of its rules. At each state of a
// rule's source it takes the state of the first rule that matches. It
// waits until each rule up to that one has a state, so a rule never
// shows before a rule above it is known. Its refresh refreshes each
// rule's source.
func (e *Engine) openFirst(s config.Status) *binding {
	key := s.Key()
	if b := e.bindings[key]; b != nil {
		return b
	}
	b := &binding{ref: s.SourceRef, watchers: map[int]func(state.State){}, triggers: map[string]bool{}}
	e.bindings[key] = b
	subs := make([]*binding, len(s.First))
	pick := func() {
		for i, r := range s.First {
			sub := subs[i]
			if !sub.has {
				return
			}
			if r.When == nil || slices.Contains(r.When, sub.now.Name) {
				e.emitted(b, sub.now)
				return
			}
		}
	}
	for i, r := range s.First {
		subs[i] = e.open(r.Key(), r.SourceRef)
		e.addWatcher(r.SourceRef, func(state.State) { pick() }, false)
	}
	b.h = firstHandle{e: e, subs: subs}
	// A rule's source that already has a state does not emit again:
	// pick once its slots are bound.
	e.post(pick)
	return b
}

// firstHandle refreshes the sources of a First status.
type firstHandle struct {
	e    *Engine
	subs []*binding
}

// Refresh refreshes each rule's source once; done runs after the last.
func (h firstHandle) Refresh(done func()) {
	seen := map[*binding]bool{}
	var list []*binding
	for _, b := range h.subs {
		if !seen[b] {
			seen[b] = true
			list = append(list, b)
		}
	}
	left := len(list)
	for _, b := range list {
		b.refresh(func() {
			left--
			if left == 0 && done != nil {
				done()
			}
		})
	}
}

// Close does nothing: the engine closes the rules' sources.
func (h firstHandle) Close() {}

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
	listeners []listener
	next      int
}

// listener is one listener of a topic; its id removes it.
type listener struct {
	id int
	fn func()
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

// listen adds a listener to a topic, until remove. It runs on the loop.
func (e *Engine) listen(name string, fn func()) (remove func()) {
	t := e.topicOf(name)
	id := t.next
	t.next++
	t.listeners = append(t.listeners, listener{id, fn})
	return func() {
		t.listeners = slices.DeleteFunc(t.listeners, func(l listener) bool { return l.id == id })
	}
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
	for _, l := range slices.Clone(t.listeners) {
		l.fn()
	}
}

// stopSources stops the tickers and the debounces of the topics, closes
// the open sources and stops the modules.
func (e *Engine) stopSources() {
	for _, t := range e.tickers {
		t.Stop()
	}
	e.tickers = nil
	for id, t := range e.polls {
		t.Stop()
		delete(e.polls, id)
	}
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
