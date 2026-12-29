// Package module is the contract between the engine and a module. A
// module is one feature: it joins a driver to the core contracts. It
// gives sources, actions and topics by name, and it can watch sources,
// run actions and change the faces of the slots that its config names.
//
// A module does not import another module. Two modules link by names
// only, for example the action "media.pause-playing".
package module

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

// Module is one feature.
type Module interface {
	// Name is the name of the module, and the prefix of its names: the
	// module "denon" gives "denon.input".
	Name() string
	// Section is the config section of the module. It can be the zero
	// Section.
	Section() Section
	// Mount starts the module, on the loop. The engine mounts a module
	// only if the config uses it. parsed is what Section.Check gave, or
	// nil. stop runs on the loop at the stop of the engine; it may be
	// nil.
	Mount(h Host, parsed any) (stop func())
}

// Section is the part of the config that a module checks.
//
// TODO(step 4): the config reads the sections through the registry.
// Until then no module has a section.
type Section struct {
	// Key is the top-level field of the section, for example "headset".
	// "" is no section.
	Key string
	// Check reads the section. Its errors are jsonx errors.
	Check func(o *jsonx.Object, env CheckEnv) (any, error)
	// Moved gives a "moved; use ..." text for each field that the
	// module removed, by its path.
	Moved map[string]string
}

// CheckEnv is what a section check can ask of the rest of the config.
type CheckEnv struct {
	// HasSlot tells if a key or a dial has this id.
	HasSlot func(id string) bool
	// HasSource tells if a source with this name is there.
	HasSource func(name string) bool
	// HasAction tells if an action with this name is there.
	HasAction func(name string) bool
}

// Host is what a module gets from the engine. The methods run on the
// loop only, except Post, Clock and Log, which are safe from any
// goroutine, and the emit functions of sources.
type Host interface {
	Clock() clock.Clock
	Log(msg string)
	// Post runs f on the loop. It never blocks.
	Post(f func())
	// Spawn runs work in its own goroutine, and the function it gives
	// back (it may be nil) on the loop. The work counts for Settle from
	// the call until its result is on the loop. ctx ends at the stop.
	Spawn(work func(ctx context.Context) func())
	// After runs f on the loop after d.
	After(d time.Duration, f func()) clock.Timer
	// Source gives a source by name. Call it in Mount.
	Source(name string, s core.Source)
	// Action gives an action by name. Call it in Mount.
	Action(name string, a core.Action)
	// Topic gives a topic by name, such as "audio". fire is safe from
	// any goroutine. Fires in a burst merge: the listeners run once,
	// 50 ms after the last fire. Call it in Mount.
	Topic(name string) (fire func())
	// Overlay changes the face of a slot that the module's config names.
	Overlay(slot string, o Overlay)
	// Guard can refuse the presses of a slot.
	Guard(slot string, g Guard)
	// Watch calls fn on the loop with the state of a source now, if it
	// has one, and at each change, until stop. It opens the source if no
	// slot uses it. A slot's own state is the source "key:<slot>".
	Watch(ref core.SourceRef, fn func(state.State)) (stop func())
	// Get gives the state of a source now, if it is open and has one.
	Get(ref core.SourceRef) (state.State, bool)
	// Do runs an action off the loop, and then (it may be nil) on the
	// loop with its result.
	Do(ref core.ActionRef, then func(core.Result))
	// Fire runs the listeners of a topic now, with no debounce.
	Fire(topic string)
	// Aim turns a dial to a target position, as the ChatMix wheel does.
	Aim(dial string, target float64)
	// Refresh runs the status of a slot again.
	Refresh(slot string)
	// Warn shows the failure face on a slot.
	Warn(slot string)
	// DeviceLane gives the lane of a target device by name, the same
	// one for every module of the engine. A command to the device takes
	// it before the module's own transport lane: see core.AcquireBoth.
	// It is safe from any goroutine.
	DeviceLane(device string) *core.Lane
}

// Overlay is a module's change of the face of one slot. The overlays of
// a slot apply in the order of the modules in the wiring.
type Overlay struct {
	// Key changes the face of a key. nil changes nothing.
	Key func(f view.Face, c Ctx) view.Face
	// Panel changes the panel of a dial. nil changes nothing.
	Panel func(p view.Panel, c Ctx) view.Panel
	// Follows are the sources whose changes draw the slot again.
	Follows []core.SourceRef
	// Topics are the topics whose fires draw the slot again.
	Topics []string
}

// Ctx is what an overlay sees.
type Ctx struct {
	// Slot is the slot that draws.
	Slot string
	// State is the state of the slot's status.
	State state.State
	// Get gives the state of a source now.
	Get func(core.SourceRef) (state.State, bool)
}

// Gestures of a press.
const (
	GesturePress     = "press"
	GestureLongPress = "longPress"
	GestureDoubleTap = "doubleTap"
)

// Press is a press that a guard checks.
type Press struct {
	Slot    string
	Gesture string
	// State is the state of the slot's status.
	State state.State
}

// Guard checks a press. A Refusal stops it.
type Guard func(p Press) *Refusal

// Refusal stops a press. The core owns the time of the flash.
type Refusal struct {
	// Log is the reason, for the log.
	Log string
	// Face changes the face of FlashSlot while it flashes. nil is the
	// failure face.
	Face func(view.Face) view.Face
	// FlashSlot is the slot that flashes. "" is the slot of the press.
	FlashSlot string
}

// KeySlot gives the slot of a key by its place: "key 3".
//
// TODO(step 4): slots get ids from the config. "key N" and "dial N"
// stay the names until then (decided).
func KeySlot(i int) string { return "key " + strconv.Itoa(i) }

// DialSlot gives the slot of a dial by its place: "dial 0".
func DialSlot(i int) string { return "dial " + strconv.Itoa(i) }

// Registry is the list of the modules of one program, in the order of
// the wiring. It has no package state: the wiring builds it.
type Registry struct {
	mods   []Module
	byName map[string]Module
}

// NewRegistry gives a registry of mods. Two modules with one name, or a
// module with no name, is an error.
func NewRegistry(mods ...Module) (*Registry, error) {
	r := &Registry{byName: map[string]Module{}}
	for _, m := range mods {
		n := m.Name()
		if n == "" {
			return nil, errors.New("a module has no name")
		}
		if _, ok := r.byName[n]; ok {
			return nil, errors.New("two modules have the name " + strconv.Quote(n))
		}
		r.byName[n] = m
		r.mods = append(r.mods, m)
	}
	return r, nil
}

// Modules gives the modules in the order of the wiring.
func (r *Registry) Modules() []Module {
	if r == nil {
		return nil
	}
	return append([]Module(nil), r.mods...)
}

// Lookup gives a module by name.
func (r *Registry) Lookup(name string) (Module, bool) {
	if r == nil {
		return nil, false
	}
	m, ok := r.byName[name]
	return m, ok
}

// Used gives the modules that the config uses, in the order of the
// wiring: a module is used when names has its name, or a name with its
// prefix ("denon" for "denon.input").
func (r *Registry) Used(names map[string]bool) []Module {
	if r == nil {
		return nil
	}
	var out []Module
	for _, m := range r.mods {
		if Uses(names, m.Name()) {
			out = append(out, m)
		}
	}
	return out
}

// Uses tells if names has name, or a name with its prefix.
//
// TODO(step 4): each module declares the bare names it owns (the
// command module owns "exec" and "follow"), and the registry asks it
// (decided). No guess from a prefix for those.
func Uses(names map[string]bool, name string) bool {
	if names[name] {
		return true
	}
	for n := range names {
		if strings.HasPrefix(n, name+".") {
			return true
		}
	}
	return false
}

// Names gives the names in order, for a log or a test.
func Names(names map[string]bool) []string {
	out := make([]string, 0, len(names))
	for n := range names {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
