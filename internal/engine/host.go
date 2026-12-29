package engine

import (
	"context"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The engine is the module.Host of its modules. host is the view of
// the engine that a module gets, so the Host methods are not on the
// Engine's own API.
type host struct{ e *Engine }

var _ module.Host = host{}

// commandModule is the module of the argv forms of the config (the
// exec action, the exec and follow sources).
const commandModule = "command"

// initHost makes the parts of the engine that the modules use.
func (e *Engine) initHost() {
	e.actions = map[string]core.Action{}
	e.sources = map[string]core.Source{}
	e.topics = map[string]*topic{}
	e.bindings = map[string]*binding{}
	e.overlays = map[string][]module.Overlay{}
	e.guards = map[string][]module.Guard{}
	e.lanes = core.NewLanes()
	// TODO(step 4): the media module gives the media source.
	e.sources[mediaSource] = media{e}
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
		Watch: func(ref core.SourceRef, fn func(state.State)) func() {
			// Watch and stop come from other goroutines; the binding is
			// the loop's.
			var stop func()
			stopped := false
			e.post(func() {
				if !stopped {
					stop = e.watch(ref, fn)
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
		if stop := m.Mount(h, nil); stop != nil {
			e.unmount = append(e.unmount, stop)
		}
	}
}

// uses gives the names that the config uses, for the choice of the
// modules: "command" when a key or a dial can run a command (an argv,
// and the playerctl of the "media" status without MPRIS), and the
// topics of the refresh lists. The output key's pauseMedia uses the
// "player" topic when there is a Player to pause.
//
// TODO(step 4): the config gives the names of its bindings and
// sections. Each module declares the bare names it owns (the command
// module owns "exec" and "follow"), and the registry asks it: no
// guess from a prefix.
func uses(cfg *config.Config, player bool) map[string]bool {
	names := map[string]bool{}
	topics := func(ts []config.Trigger) {
		for _, t := range ts {
			if t.Topic != "" {
				names[t.Topic] = true
			}
		}
	}
	for _, k := range cfg.Keys {
		switch k := k.(type) {
		case *config.CommandKey:
			names[commandModule] = true
			topics(k.Refresh)
			if k.Headset.Role == config.HeadsetOutput && k.Headset.PauseMedia && player {
				names[config.TopicPlayer] = true
			}
		case *config.MediaKey:
			names[commandModule] = true
			topics(k.Refresh)
		case *config.CameraKey:
			names[commandModule] = true
			topics(k.Power.Refresh)
		}
	}
	for _, d := range cfg.Dials {
		if d != nil {
			names[commandModule] = true
			topics(d.Refresh)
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

// Overlay keeps the overlay of a slot.
//
// TODO(step 5): the draw of a slot applies its overlays. No module
// gives one yet.
func (h host) Overlay(slot string, o module.Overlay) {
	h.e.overlays[slot] = append(h.e.overlays[slot], o)
}

// Guard keeps the guard of a slot.
//
// TODO(step 5, step 8): the press of a slot asks its guards, and the
// core flashes a refusal. No module gives one yet.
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
		if d != nil && module.DialSlot(i) == dial {
			d.turns.To(target)
		}
	}
}

// Refresh runs the status of a slot again.
func (h host) Refresh(slot string) {
	if c := h.e.slot(slot); c != nil {
		c.refreshStatus()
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
	refreshStatus()
	warnNow()
}

// slot gives the control of a slot, or nil.
func (e *Engine) slot(name string) slotted {
	for i, k := range e.keys {
		if s, ok := k.(slotted); ok && module.KeySlot(i) == name {
			return s
		}
	}
	for i, d := range e.dials {
		if d != nil && module.DialSlot(i) == name {
			return d
		}
	}
	return nil
}
