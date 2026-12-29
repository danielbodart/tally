package engine

import (
	"context"
	"sort"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

// The engine is the module.Host of its modules. host is the view of
// the engine that a module gets, so the Host methods are not on the
// Engine's own API.
type host struct{ e *Engine }

var _ module.Host = host{}

// initHost makes the parts of the engine that the modules use.
func (e *Engine) initHost() {
	e.actions = map[string]core.Action{}
	e.sources = map[string]core.Source{}
	e.topics = map[string]*topic{}
	e.bindings = map[string]*binding{}
	e.polls = map[int]*clock.Ticker{}
	e.overlays = map[string][]module.Overlay{}
	e.guards = map[string][]module.Guard{}
	e.lanes = core.NewLanes()
	e.exec = &core.Executor{
		Lookup: func(name string) (core.Action, bool) {
			e.amu.Lock()
			defer e.amu.Unlock()
			a, ok := e.actions[name]
			return a, ok
		},
		Go: func(f func()) {
			e.addBusy(1)
			go func() {
				defer e.addBusy(-1)
				f()
			}()
		},
		Clock: e.d.Clock,
		Park:  e.park,
		Watch: func(ref core.SourceRef, every time.Duration, fn func(state.State)) func() {
			// Watch and stop come from other goroutines; the binding is
			// the loop's.
			var stop func()
			stopped := false
			e.post(func() {
				if !stopped {
					stop = e.watchWait(ref, every, fn)
				}
			})
			return func() {
				e.post(func() {
					stopped = true
					if stop != nil {
						stop()
					}
				})
			}
		},
	}
}

// mount mounts the modules that the config uses, in the order of the
// wiring.
func (e *Engine) mount() {
	h := host{e}
	for _, m := range e.d.Modules.Used(uses(e.cfg, e.d.Player != nil)) {
		if stop := m.Mount(h, e.cfg.Sections[m.Section().Key]); stop != nil {
			e.unmount = append(e.unmount, stop)
		}
	}
}

// uses gives the names that the config uses, for the choice of the
// modules (see config.Names). The output key's pauseMedia listens to the
// "media" topic when there is a Player to pause. The mic key's headset
// switch mutes the input with the audio module's actions.
//
// TODO(step 8): the headset module names the actions of the media and
// audio modules.
func uses(cfg *config.Config, player bool) map[string]bool {
	names := cfg.Names()
	for _, k := range cfg.Keys {
		k, ok := k.(*config.CommandKey)
		if !ok {
			continue
		}
		switch {
		case k.Headset.Role == config.HeadsetOutput && k.Headset.PauseMedia && player:
			names[mediaTopic] = true
		case k.Headset.Role == config.HeadsetMic:
			names[muteInput] = true
			names[unmuteInput] = true
		}
	}
	return names
}

func (h host) Clock() clock.Clock { return h.e.d.Clock }
func (h host) Log(msg string)     { h.e.log(msg) }
func (h host) Post(f func())      { h.e.post(f) }

func (h host) Spawn(work func(ctx context.Context) func()) {
	ctx := h.e.ctx
	h.e.spawn(func() func() { return work(ctx) })
}

func (h host) After(d time.Duration, f func()) clock.Timer { return h.e.after(d, f) }

func (h host) Source(name string, s core.Source) { h.e.sources[name] = s }

func (h host) Action(name string, a core.Action) {
	h.e.amu.Lock()
	defer h.e.amu.Unlock()
	h.e.actions[name] = a
}

func (h host) Topic(name string) func() { return h.e.addTopic(name) }

func (h host) Listen(topic string, fn func()) func() { return h.e.listen(topic, fn) }

// Overlay keeps the overlay of a slot. The draw of the slot applies its
// overlays, in the order of the wiring; see overlayKey.
func (h host) Overlay(slot string, o module.Overlay) {
	h.e.overlays[slot] = append(h.e.overlays[slot], o)
}

// Guard keeps the guard of a slot. A press of the slot asks its guards,
// in the order of the wiring; see refused.
func (h host) Guard(slot string, g module.Guard) { h.e.guards[slot] = append(h.e.guards[slot], g) }

func (h host) Watch(ref core.SourceRef, fn func(state.State)) func() { return h.e.watch(ref, fn) }

func (h host) Get(ref core.SourceRef) (state.State, bool) {
	b := h.e.bindings[ref.Key()]
	if b == nil || !b.has {
		return state.State{}, false
	}
	return b.now, true
}

func (h host) Do(ref core.ActionRef, then func(core.Result)) { h.e.do(ref, then) }
func (h host) Fire(topic string)                             { h.e.fire(topic) }
func (h host) DeviceLane(device string) *core.Lane           { return h.e.lanes.Device(device) }

// Aim turns a dial to a target, as the ChatMix wheel does.
func (h host) Aim(dial string, target float64) {
	for i, d := range h.e.dials {
		if d != nil && h.e.cfg.DialSlot(i) == dial {
			d.turns.To(target)
		}
	}
}

// Refresh runs the status of the slots again, each shared source once.
func (h host) Refresh(slots ...string) {
	var bs []*binding
	for _, slot := range slots {
		if c := h.e.slot(slot); c != nil {
			bs = append(bs, c.binding())
		}
	}
	refreshAll(bs...)
}

// Followers gives the slots whose refresh lists have the topic: the
// keys, then the dials.
func (h host) Followers(topic string) []string {
	var out []string
	has := func(ts []config.Trigger) bool {
		for _, t := range ts {
			if t.Topic == topic {
				return true
			}
		}
		return false
	}
	for i, k := range h.e.cfg.Keys {
		if k, ok := k.(*config.CommandKey); ok && has(k.Refresh) {
			out = append(out, h.e.cfg.KeySlot(i))
		}
	}
	for i, d := range h.e.cfg.Dials {
		if d != nil && has(d.Refresh) {
			out = append(out, h.e.cfg.DialSlot(i))
		}
	}
	return out
}

// Redraw draws a slot again.
func (h host) Redraw(slot string) {
	if c := h.e.slot(slot); c != nil {
		c.draw()
	}
}

// Warn shows the failure face on a slot.
func (h host) Warn(slot string) {
	if c := h.e.slot(slot); c != nil {
		c.warnNow()
	}
}

// slotted is a control that a module can name.
type slotted interface {
	draw()
	binding() *binding
	warnNow()
	// flashFace shows a refused press for WarnFor: the face of a key
	// over its overlays, or the failure face of a dial.
	flashFace(face func(view.Face, module.Ctx) view.Face)
}

// refused asks the guards of a slot about a press with a gesture. The
// first refusal logs "<slot> <gesture>: <reason>", flashes its slot and
// tells true: the press then does nothing.
func (e *Engine) refused(slot, gesture string, s state.State) bool {
	for _, g := range e.guards[slot] {
		r := g(module.Press{Slot: slot, Gesture: gesture, State: s})
		if r == nil {
			continue
		}
		e.log(slot + " " + gesture + ": " + r.Log)
		to := r.FlashSlot
		if to == "" {
			to = slot
		}
		if c := e.slot(to); c != nil {
			c.flashFace(r.Face)
		}
		return true
	}
	return false
}

// followOverlays draws a slot again at each emit of a source that one
// of its overlays follows, and at each fire of a topic that it names:
// once for each source or topic, also when two overlays name it.
func (e *Engine) followOverlays() {
	slots := make([]string, 0, len(e.overlays))
	for slot := range e.overlays {
		slots = append(slots, slot)
	}
	sort.Strings(slots)
	for _, slot := range slots {
		redraw := func() {
			if c := e.slot(slot); c != nil {
				c.draw()
			}
		}
		seen := map[string]bool{}
		for _, o := range e.overlays[slot] {
			for _, ref := range o.Follows {
				if !seen["source\x00"+ref.Key()] {
					seen["source\x00"+ref.Key()] = true
					e.addWatcher(ref, func(state.State) { redraw() }, false)
				}
			}
			for _, t := range o.Topics {
				if !seen["topic\x00"+t] {
					seen["topic\x00"+t] = true
					e.listen(t, redraw)
				}
			}
		}
	}
}

// overlayCtx is what the overlays of a slot see.
func (e *Engine) overlayCtx(slot string, s state.State, selected string) module.Ctx {
	return module.Ctx{Slot: slot, State: s, Selected: selected, Get: host{e}.Get}
}

// keyCtx is what the overlays and the refusals of key i see.
func (e *Engine) keyCtx(i int, k *config.CommandKey, s state.State, selected string) module.Ctx {
	c := e.overlayCtx(e.keyName(i), s, selected)
	c.Hold = e.holdOf(i)
	c.Face = func(st state.State) view.Face { return face.Select(k.Face, k.States, st) }
	c.Base = face.Select(k.Face, nil, state.State{})
	return c
}

// overlayKey applies the overlays of key i to the face of its state.
// selected is the configured state that the face uses.
func (e *Engine) overlayKey(i int, k *config.CommandKey, f view.Face, s state.State, selected string) view.Face {
	os := e.overlays[e.keyName(i)]
	if len(os) == 0 {
		return f
	}
	c := e.keyCtx(i, k, s, selected)
	for _, o := range os {
		if o.Key != nil {
			f = o.Key(f, c)
		}
	}
	return f
}

// overlayPanel applies the overlays of a slot to the panel of its
// state.
func (e *Engine) overlayPanel(slot string, p view.Panel, s state.State) view.Panel {
	os := e.overlays[slot]
	if len(os) == 0 {
		return p
	}
	c := e.overlayCtx(slot, s, "")
	for _, o := range os {
		if o.Panel != nil {
			p = o.Panel(p, c)
		}
	}
	return p
}

// slot gives the control of a slot, or nil. A slot is the id of a key
// or a dial, or "key N" and "dial N" for one with no id.
func (e *Engine) slot(name string) slotted {
	for i, k := range e.keys {
		if s, ok := k.(slotted); ok && e.cfg.KeySlot(i) == name {
			return s
		}
	}
	for i, d := range e.dials {
		if d != nil && e.cfg.DialSlot(i) == name {
			return d
		}
	}
	return nil
}
