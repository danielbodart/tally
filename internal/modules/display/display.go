// Package display is the display module. It gives:
//
//   - the source "display": the power of the computer's display. Its
//     name is "on", "off" (the monitors are off), or "none" when tally
//     cannot know: no session bus, or no desktop that tells it. It has
//     no fields.
//   - the topic "display": the power of the display changes.
//
// The module only tells the state. The core's "sleep" can follow it:
// "sleep": {"source": "display", "state": "off"} turns the deck off
// while the monitors are off.
//
// The driver is in Options: on Linux, GNOME's Mutter over the session
// bus (see Linux). A missing bus or desktop is the state "none", not a
// failure.
package display

import (
	"context"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The names of the module.
const (
	Name   = "display"
	Source = "display"
	Topic  = "display"
)

// Power is a state of the display: the name of the source's state.
type Power string

// The powers of the display.
const (
	On   Power = "on"
	Off  Power = "off"
	None Power = "none"
)

// Watcher is the driver: it tells the power of the display.
type Watcher interface {
	// Watch starts the watch and returns at once. It calls tell with
	// the power at the start and at each change, from a goroutine of its
	// own, until ctx ends. It may tell the same power twice. tell never
	// blocks.
	Watch(ctx context.Context, tell func(Power))
}

// Options are the drivers. A nil Watcher gives the state "none", which
// never changes.
type Options struct {
	Watcher Watcher
}

// New gives the display module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct{ o Options }

func (*mod) Name() string            { return Name }
func (*mod) Section() module.Section { return module.Section{} }

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: []string{Source}, Topics: []string{Topic}}
}

// Mount starts the watch. The engine mounts the module only when the
// config uses the source or the topic, so a deck with no display (the
// AV deck) never connects to a bus.
func (m *mod) Mount(h module.Host, _ any) func() {
	p := &power{emits: map[int]func(state.State){}}
	h.Source(Source, p)
	fire := h.Topic(Topic)
	if m.o.Watcher == nil {
		p.set(None)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	// The watch is the driver's own goroutine: it does not count as
	// work, only its posts do.
	m.o.Watcher.Watch(ctx, func(v Power) {
		h.Post(func() {
			if p.set(v) {
				fire()
			}
		})
	})
	return cancel
}

// power is the source: the last power, and the emits of its opens. The
// loop owns it.
type power struct {
	has   bool
	now   Power
	emits map[int]func(state.State)
	next  int
}

// set keeps a power and emits it, also when it is the same again: the
// sleep then turns off a deck that a touch woke. It tells if the power
// changed.
func (p *power) set(v Power) bool {
	changed := !p.has || p.now != v
	p.has, p.now = true, v
	for i := range p.next {
		if e := p.emits[i]; e != nil {
			e(state.New(string(v)))
		}
	}
	return changed
}

func (p *power) Open(_ core.Env, emit func(state.State)) core.Handle {
	id := p.next
	p.next++
	p.emits[id] = emit
	if p.has {
		emit(state.New(string(p.now)))
	}
	return handle{p, id}
}

type handle struct {
	p  *power
	id int
}

// Refresh has nothing to observe: the driver tells each change.
func (h handle) Refresh(done func()) {
	if done != nil {
		done()
	}
}

func (h handle) Close() { delete(h.p.emits, h.id) }

// Samples are sample states of the source, for `tally render`.
func (*mod) Samples(src string) []module.Sample {
	if src != Source {
		return nil
	}
	return []module.Sample{
		{Name: "on", State: state.New(string(On))},
		{Name: "off", State: state.New(string(Off))},
		{Name: "none", State: state.New(string(None))},
	}
}

var _ module.Sampler = (*mod)(nil)
