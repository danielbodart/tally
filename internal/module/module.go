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

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/view"
)

// Module is one feature.
type Module interface {
	// Name is the name of the module, and the prefix of its names: the
	// module "denon" gives "denon.input".
	Name() string
	// Section is the config section of the module. It can be the zero
	// Section.
	Section() Section
	// Provides gives the names that the module gives. The config checks
	// its names with them, and the engine mounts the module only when
	// the config uses one of them or has its section.
	Provides() Provides
	// Mount starts the module, on the loop. The engine mounts a module
	// only if the config uses it. parsed is what Section.Check gave, or
	// nil. stop runs on the loop at the stop of the engine; it may be
	// nil.
	Mount(h Host, parsed any) (stop func())
}

// Provides are the names, and the apps, that a module gives: full names, such as
// "exec" or "media.pause-playing". The registry asks the modules for
// them; it does not guess from a prefix.
type Provides struct {
	Sources []string
	Actions []string
	Topics  []string
	// Apps are the apps for a surface with pages.
	Apps []App
}

// Section is the part of the config that a module checks.
type Section struct {
	// Key is the top-level field of the section, for example "headset".
	// "" is no section.
	Key string
	// Check reads the section. Its errors are jsonx errors. It runs
	// after the keys and the dials, so env can tell their ids.
	Check func(o *jsonx.Object, env CheckEnv) (any, error)
	// Moved gives the text after "moved; use " for each form that the
	// module removed. The key tells where the form is:
	//
	//	"key.<field>"     a field of a key, such as "key.art"
	//	"dial.<field>"    a field of a dial
	//	"panel.<field>"   a field of a dial's panel
	//	"kind.<name>"     a key kind, such as "kind.media"
	//	"status.<name>"   a status that is a string, such as "status.media"
	//	"refresh.<name>"  a refresh trigger name, such as "refresh.player"
	Moved map[string]string
	// Args gives the first arguments that the module's sources take,
	// by source, from what Check gave: for example the names of the
	// switchers of the "atem" source. parsed is nil when the file has no
	// section. nil Args tells nothing.
	Args func(parsed any) map[string][]string
	// Link checks what the section names in the sections of other
	// modules, with env.SourceArgs. It runs after Check of every
	// section. Its errors are jsonx errors. nil is no check.
	Link func(parsed any, env CheckEnv) error
	// Signal gives an infrared code of the section by the names of its
	// device and its code, from what Check gave. nil has no codes.
	Signal func(parsed any, device, code string) (Signal, error)
}

// Signal is an infrared code that a surface can send by itself.
type Signal struct {
	Protocol, Value string // such as "rc6-6-28" and "0x0081ACC"
	Frames          int
}

// CheckEnv is what a section check can ask of the rest of the config.
type CheckEnv struct {
	// HasKey tells if a key has this id. Dials are not keys: they draw
	// no key overlays.
	HasKey func(id string) bool
	// HasSource tells if a source with this name is there.
	HasSource func(name string) bool
	// HasAction tells if an action with this name is there.
	HasAction func(name string) bool
	// KeyStatus gives the status of the key with this id, if it has
	// one.
	KeyStatus func(id string) (core.SourceRef, bool)
	// HasDial tells if a dial has this id.
	HasDial func(id string) bool
	// DialAims tells if Host.Aim can turn the dial with this id: it has
	// a balance panel and a turn.
	DialAims func(id string) bool
	// Action reads an action in any form of a key's "press": a
	// command, {"action": name, "args": [...]} or a composite action.
	// Its errors are jsonx errors, so only a check that defers
	// jsonx.Catch can call it.
	Action func(v any, path string) core.ActionRef
	// SourceArgs gives the first arguments that a source takes, from
	// the Args of its module's section. ok is false when no module
	// tells them. It is set only in Link.
	SourceArgs func(source string) (args []string, ok bool)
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
	// Sleep waits for d on the clock, parked: a Settle does not wait
	// for it, so a test that settles can move the clock. It is false
	// when ctx ended first. It is safe from any goroutine.
	Sleep(ctx context.Context, d time.Duration) bool
	// Source gives a source by name. Call it in Mount.
	Source(name string, s core.Source)
	// Action gives an action by name. Call it in Mount.
	Action(name string, a core.Action)
	// Topic gives a topic by name, such as "audio". fire is safe from
	// any goroutine. Fires in a burst merge: the listeners run once,
	// 50 ms after the last fire. Call it in Mount.
	Topic(name string) (fire func())
	// Listen calls fn on the loop at each fire of a topic, after the
	// debounce of the topic, until stop.
	Listen(topic string, fn func()) (stop func())
	// Overlay changes the face of a slot that the module's config names.
	Overlay(slot string, o Overlay)
	// Guard can refuse the presses of a slot. The core logs the
	// refusal and flashes its face for FailFor.
	Guard(slot string, g Guard)
	// Watch calls fn on the loop with the state of a source now, if it
	// has one, and at each change, until stop. It opens the source if no
	// slot uses it. The state of a key is the source KeySource(slot).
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
	// Refresh runs the status of the slots again: a source that two of
	// them share runs once.
	Refresh(slots ...string)
	// Followers gives the slots whose refresh lists have a topic, in
	// the order of the config: the keys, then the dials.
	Followers(topic string) []string
	// Redraw draws a slot again, for example when what its overlay
	// shows changed.
	Redraw(slot string)
	// Warn shows the failure face on a slot.
	Warn(slot string)
	// DeviceLane gives the lane of a target device by name, the same
	// one for every module of the engine. A command to the device takes
	// it before the module's own transport lane: see core.AcquireBoth.
	// It is safe from any goroutine.
	DeviceLane(device string) *core.Lane
}

// Overlay is a module's change of the face of one slot. The overlays of
// a slot apply in the order of the modules in the wiring: each one gets
// the face that the one before it gave. An overlay that gives a new face
// (such as the hold face of the camera key) drops the changes before
// it, so the wiring puts such modules first.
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
	// Selected is the name of the slot's configured state that its face
	// uses for State: State.Name, else "default", else "".
	Selected string
	// Get gives the state of a source now. It can be nil: `tally
	// render` has no sources.
	Get func(core.SourceRef) (state.State, bool)
	// Hold is the progress of the ring of a long press on the key, 0 to
	// 1. 0 is no hold.
	Hold float64
	// Face gives the face of the slot for another state, as the config
	// gives it: the key's own face and the face of the state's name.
	// An overlay reads the tone or the icon of a state with it, for
	// example the tone of the state that a fade goes to.
	Face func(state.State) view.Face
	// Base is the key's own face, with no state: for example its own
	// icon, in place of the icon of a state.
	Base view.Face
}

// KeySourcePrefix is the start of the name of a key's source: see
// KeySource.
const KeySourcePrefix = "key:"

// KeySource is the source of a key's state, for Host.Watch and
// Host.Get: the engine emits it at each new state of the key's status,
// before the key draws. Its name is the name of the key's configured
// state that the state picks ("default", or "" when the key has no
// such state), and its fields are the fields of the state.
func KeySource(slot string) core.SourceRef { return core.SourceRef{Name: KeySourcePrefix + slot} }

// Uses is a parsed section that runs the actions or opens the sources of
// other modules, such as the command that the camera module runs for
// the power. The config adds the names to the names that it uses, so
// that those modules mount.
type Uses interface {
	Uses() []string
}

// FailFor is how long the failure face shows: after a failed press or
// turn, and on a face that an overlay marks as failed.
const FailFor = 1500 * time.Millisecond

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
	// Log is the reason, for the log: "<slot> <gesture>: <Log>".
	Log string
	// Face changes the face of FlashSlot while it flashes: it gets the
	// face with the overlays, and the Ctx of FlashSlot. nil is the
	// failure face.
	Face func(f view.Face, c Ctx) view.Face
	// FlashSlot is the slot that flashes. "" is the slot of the press.
	FlashSlot string
}

// KeySlot gives the slot of a key with no id, by its place: "key 3".
// A key with an id has its id as its slot.
func KeySlot(i int) string { return "key " + strconv.Itoa(i) }

// DialSlot gives the slot of a dial with no id, by its place: "dial 0".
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
// wiring: a module is used when names has one of the names that it
// provides, or the key of its section.
func (r *Registry) Used(names map[string]bool) []Module {
	if r == nil {
		return nil
	}
	var out []Module
	for _, m := range r.mods {
		if uses(names, m) {
			out = append(out, m)
		}
	}
	return out
}

func uses(names map[string]bool, m Module) bool {
	if k := m.Section().Key; k != "" && names[k] {
		return true
	}
	p := m.Provides()
	for _, a := range p.Apps {
		if names[a.Name] {
			return true
		}
	}
	for _, l := range [][]string{p.Sources, p.Actions, p.Topics} {
		for _, n := range l {
			if names[n] {
				return true
			}
		}
	}
	return false
}

// HasSource tells if a module gives a source with this name.
func (r *Registry) HasSource(name string) bool {
	return r.has(name, func(p Provides) []string { return p.Sources })
}

// HasAction tells if a module gives an action with this name.
func (r *Registry) HasAction(name string) bool {
	return r.has(name, func(p Provides) []string { return p.Actions })
}

// HasTopic tells if a module gives a topic with this name.
func (r *Registry) HasTopic(name string) bool {
	return r.has(name, func(p Provides) []string { return p.Topics })
}

func (r *Registry) has(name string, of func(Provides) []string) bool {
	if r == nil {
		return false
	}
	for _, m := range r.mods {
		for _, n := range of(m.Provides()) {
			if n == name {
				return true
			}
		}
	}
	return false
}

// Apps gives the apps of all modules, in the order of the wiring.
func (r *Registry) Apps() []App {
	var out []App
	for _, m := range r.Modules() {
		out = append(out, m.Provides().Apps...)
	}
	return out
}

// Topics gives the names of the topics of all modules, in the order of
// the wiring, for an error message.
func (r *Registry) Topics() []string {
	var out []string
	if r == nil {
		return out
	}
	for _, m := range r.mods {
		out = append(out, m.Provides().Topics...)
	}
	return out
}

// Sections gives the sections of the modules that have one, in the
// order of the wiring.
func (r *Registry) Sections() []Section {
	var out []Section
	if r == nil {
		return out
	}
	for _, m := range r.mods {
		if s := m.Section(); s.Key != "" {
			out = append(out, s)
		}
	}
	return out
}

// Moved gives the "moved; use ..." text of a removed form, from the
// Moved tables of all modules. See Section.Moved for the keys.
func (r *Registry) Moved(key string) (string, bool) {
	if r == nil {
		return "", false
	}
	for _, m := range r.mods {
		if t, ok := m.Section().Moved[key]; ok {
			return t, true
		}
	}
	return "", false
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

// Sampler is a module that gives sample states of its sources, for the
// sample faces of `tally render`.
type Sampler interface {
	// Samples gives the samples of a source, or none.
	Samples(source string) []Sample
}

// Sample is one sample state, with a name for its file.
type Sample struct {
	Name  string
	State state.State
}

// Reader is a module that can read one of its sources once, with no
// Host and no mount: `tally render --live` draws the state now with it.
type Reader interface {
	// Read gives the state of the source of ref now. ok is false for a
	// source that the module cannot read once. parsed is what the
	// module's Section.Check gave, or nil. Read blocks; it runs off the
	// loop.
	Read(ctx context.Context, parsed any, ref core.SourceRef) (s state.State, ok bool)
}

// SampleArt is the image URL of a sample: `tally render` shows a sample
// image for it.
const SampleArt = "sample:art"

// FaceSampler is a module that gives sample faces of the slots that its
// section names, for `tally render`: the faces that its overlays give.
// It is the one render interface of an overlay. The faces of the
// module that gives the key's status source are all the samples of the
// key, in place of the generic ones (the states, FAILED and the hold).
// The faces of the other modules come after the generic samples.
type FaceSampler interface {
	// SampleFaces gives the samples of a key. parsed is what the
	// module's Section.Check gave.
	SampleFaces(parsed any, k SampleKey) []FaceSample
}

// SampleKey is the key that a FaceSampler gives samples of.
type SampleKey struct {
	Slot string
	// Face gives the face of a state of the key, with no overlay.
	Face func(state.State) view.Face
	// Selected gives the name of the key's configured state that a
	// state picks, as Ctx.Selected.
	Selected func(state.State) string
	// Base is the key's own face, as Ctx.Base.
	Base view.Face
	// States are the names of the key's configured states, in the
	// order of the config.
	States []string
}

// FaceSample is one sample face, with a name for its file. `tally
// render` gives the file the slug of the name: "headset-Arctis live"
// is "headset-arctis-live".
type FaceSample struct {
	Name string
	Face view.Face
}

// Failures gives the log lines of a failed action: one line for each
// failed leaf, with its path in a composite action ("key 3 press
// all[1]: ..."). A single command is "key 3 press: <command> exited 1:
// <the last line of its stderr>". A result that did not fail gives
// none.
func Failures(what string, r core.Result) []string {
	if !r.Failed() {
		return nil
	}
	fs := core.Failures(r)
	if len(fs) == 0 {
		return []string{Failure(what, r)}
	}
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		w := what
		if f.Path != "" {
			w += " " + f.Path
		}
		out = append(out, Failure(w, f.Result))
	}
	return out
}

// Failure gives the log line of one failed action: its name (for a
// command, the command as a shell shows it), its code and the last line
// of its stderr, if any.
func Failure(what string, r core.Result) string {
	msg := what + ": " + r.Name + " exited " + jsfmt.String(float64(r.Code))
	if s := jsfmt.Trim(r.Stderr); s != "" {
		msg += ": " + s[strings.LastIndexByte(s, '\n')+1:]
	}
	return msg
}

// Commander is a module with its own command line: `tally <name> ...`,
// where name is the module's name, such as `tally ir learn`. The
// command needs no config and no deck.
type Commander interface {
	// Usage gives the lines of the command for the usage text, in its
	// form: "  tally ir learn [--device PATH]   ...".
	Usage() string
	// Command runs the command with the arguments after the name. It
	// blocks until the command ends or ctx ends (at SIGINT or SIGTERM).
	// print writes one line to stdout; log writes one line to stderr.
	Command(ctx context.Context, args []string, print, log func(string)) error
}
