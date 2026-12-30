// Package config reads the layout from one JSON file, schema version 2.
// It checks every field and says where a mistake is, so a bad file fails
// at start and not on a press. Only the first error is told, so the
// order of the checks decides which one shows.
//
// The modules of the wiring check their own parts: the registry gives
// the names of their sources, actions and topics, their sections, and
// the "moved; use ..." texts of the forms that they removed.
//
// The JSON reader keeps the order of object keys: the order of the
// states decides the files of `tally render`, and the first unknown
// field decides the error.
package config

import (
	"slices"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The deck has 8 keys and 4 dials.
const (
	KeyCount  = 8
	DialCount = 4
	// MaxInset is the largest key area inset: it leaves a face of 40 px.
	MaxInset = 40
)

// Error is a mistake in the config: "<path>: <message>". It is the
// error of jsonx, so that a module's check gives the same type.
type Error = jsonx.Error

// Version is the schema version that this tally reads.
const Version = 2

// Argv is a command: a program and its arguments, with no shell.
type Argv []string

// Trigger is one entry of a refresh list: one of a topic, an interval
// or a follow command.
type Trigger struct {
	// Topic is the name of a topic that a module gives, such as "audio".
	Topic string
	// Seconds is the period of an interval trigger: 0.1..86400.
	Seconds float64
	// Follow is the command of a follow trigger.
	Follow Argv
}

// Status is the source of a slot's state: a command (the source
// "exec") or a source of a module. The zero Status is no status.
//
// A status can also be First: an ordered list of rules over some
// sources. The state of the first rule that matches is the state of the
// slot. Then SourceRef names the list ("first", with the keys of the
// rules), so slots with the same list share one binding.
type Status struct {
	core.SourceRef
	First []StatusRule
}

// FirstStatus is the name of a First status.
const FirstStatus = "first"

// StatusRule is one rule of a First status: it matches when its source
// shows one of When. The last rule has no When: it matches any state.
type StatusRule struct {
	core.SourceRef
	When []string
}

// IsSet tells if there is a status.
func (s Status) IsSet() bool { return s.Name != "" }

// Action is what a press, a gesture or a turn runs: a command (the
// action "exec"), an action of a module, or a composite action. nil is
// none.
type Action = *core.ActionRef

// Key is a key of the config: always a *CommandKey, the generic key.
type Key interface{ isKey() }

// Gestures are the optional long press and double tap of a key. A key
// with neither acts at once on key down.
type Gestures struct {
	// LongPress runs when the key is held for the theme's long press
	// time. The tap then acts on the release. nil is none.
	LongPress Action
	// DoubleTap runs on a second tap within the theme's double-tap time.
	// A single tap then waits that time. nil is none.
	DoubleTap Action
}

// Any tells if the key has a gesture.
func (g Gestures) Any() bool { return g.LongPress != nil || g.DoubleTap != nil }

// CommandKey is the generic key: it runs an action on a press and shows
// the state of its status.
type CommandKey struct {
	// ID names the key for the modules' sections. "" is none.
	ID string
	// Title names the key on the strip views of its press. "" is its
	// label, else its slot.
	Title string
	Press Action
	Gestures
	Status  Status
	Face    face.Spec
	States  face.States
	Refresh []Trigger
}

func (*CommandKey) isKey() {}

// Directions are the words that replace {direction} in a turn command.
type Directions struct {
	Left, Right string
}

// Dial is one dial with its LCD panel.
type Dial struct {
	// ID names the dial for the modules' sections. "" is none.
	ID string
	// Turn may hold {direction} and {step} in its arguments.
	Turn Action
	// Directions default to down and up.
	Directions Directions
	// Step is 0..1000 (default 1).
	Step    float64
	Press   Action
	Status  Status
	Refresh []Trigger
	Panel   panel.Spec
	// Big, when it is not nil, shows the big view of the dial over the
	// whole strip at a turn or a push, for a time.
	Big *Big
	// List, when it is not nil, makes the dial a list dial: a turn moves
	// a cursor over the items of the status (the list convention of
	// panel.ListSpec), and a press selects the item at the cursor. Status
	// is then the source of the list, the panel is a list panel, and the
	// dial has no Turn and no Press.
	List *List
}

// List is the list of a list dial.
type List struct {
	// Select runs on a press, with the vars {value}, {item} and {index}
	// of the item at the cursor.
	Select core.ActionRef
	// Live, if it is not empty, gives a status for some items, by value:
	// a dot marks each item whose status has the state LiveState. The
	// dots then do not mark the item now.
	Live []LiveItem
	// Items, if it is not empty, are the items of the list, from the
	// config. The status then gives the value of the item now: in the
	// field Current, or in the state name when Current is "".
	Items   []ListItem
	Current string
}

// Big is the big view of a dial.
type Big struct {
	// Hold is how long the view stays after the last turn or push, in
	// milliseconds. 0 is the hold time of the theme (theme.strip.holdMs),
	// which the work queue uses too.
	Hold int
	// Detail is the caption below the bar at the left: a template with
	// {field}. Hint is the caption at the right.
	Detail, Hint string
	Icon         *theme.Icon
}

// ListItem is one item of a list from the config.
type ListItem struct {
	Value, Label string
}

// LiveItem is the status of one item of a list, for its dot.
type LiveItem struct {
	Value  string
	Status Status
}

// RunningState is the state of a key while its own press runs, if the
// key has a state of that name.
const RunningState = "running"

// FailedState is the state of a key after its press failed, if the key
// has a state of that name. It shows with the failure look of the
// theme until any input, or for theme.strip.failMs.
const FailedState = "failed"

// LiveState is the state name of a live item.
const LiveState = "live"

// Config is the whole layout.
type Config struct {
	// Version is the schema version: always Version.
	Version int
	// Brightness is 0..100 (default 70); a fraction is allowed.
	Brightness float64
	KeyArea    view.KeyArea
	// Keys: 0..3 is the top row, left to right; 4..7 the bottom row. nil
	// is a key with nothing on it.
	Keys [KeyCount]Key
	// Dials, left to right. nil is a dial with a blank panel.
	Dials [DialCount]*Dial
	// Theme is the layout of the faces and panels: theme.Defaults() with
	// the fields of the "theme" object.
	Theme theme.Layout
	// Sleep tells when the deck sleeps.
	Sleep Sleep
	// Sections are the parsed sections of the modules, by their key.
	Sections map[string]any
	// Pages are the pages, in the order of the file.
	Pages []Page
	// Strip is the controls of the touch strip, or nil: the strip then
	// shows the panels of the dials.
	Strip *Strip
	// Surfaces are the surfaces beside the deck, in the order of the file.
	Surfaces []Surface
}

// BasePage is the name of the page of the config's own keys and dials:
// the state of the "page" source when no page shows.
const BasePage = "base"

// Page is a set of keys and dials over the config's own keys and dials:
// a slot that the page sets shows the page's key or dial, the other
// slots show the config's own.
type Page struct {
	ID string
	// Keys and Dials are the slots of the page. nil is the config's own
	// key or dial in that slot.
	Keys  [KeyCount]Key
	Dials [DialCount]*Dial
	// When, if its source is set, shows the page while the source has
	// the state, and the config's own slots again when it changes.
	When When
}

// When is a state of a source: {"source": ..., "state": ...}.
type When struct {
	Source core.SourceRef
	State  string
}

// IsSet tells if the page follows a source.
func (w When) IsSet() bool { return w.Source.Name != "" }

// PageKeySlot gives the slot of key i of page p: its id, or "<page> key
// i".
func (c *Config) PageKeySlot(p, i int) string {
	if k, ok := c.Pages[p].Keys[i].(*CommandKey); ok && k.ID != "" {
		return k.ID
	}
	return c.Pages[p].ID + " key " + itoa(i)
}

// PageDialSlot gives the slot of dial i of page p: its id, or "<page>
// dial i".
func (c *Config) PageDialSlot(p, i int) string {
	if d := c.Pages[p].Dials[i]; d != nil && d.ID != "" {
		return d.ID
	}
	return c.Pages[p].ID + " dial " + itoa(i)
}

// AllKeys gives the config's own keys, then the keys of each page.
func (c *Config) AllKeys() []Key {
	out := append([]Key(nil), c.Keys[:]...)
	for _, p := range c.Pages {
		out = append(out, p.Keys[:]...)
	}
	return out
}

// AllDials gives the config's own dials, then the dials of each page.
func (c *Config) AllDials() []*Dial {
	out := append([]*Dial(nil), c.Dials[:]...)
	for _, p := range c.Pages {
		out = append(out, p.Dials[:]...)
	}
	return out
}

// KeySlot gives the slot of key i: its id, or "key i".
func (c *Config) KeySlot(i int) string {
	if k, ok := c.Keys[i].(*CommandKey); ok && k.ID != "" {
		return k.ID
	}
	return "key " + itoa(i)
}

// DialSlot gives the slot of dial i: its id, or "dial i".
func (c *Config) DialSlot(i int) string {
	if d := c.Dials[i]; d != nil && d.ID != "" {
		return d.ID
	}
	return "dial " + itoa(i)
}

// Names gives the names that the config uses, for the choice of the
// modules: the source of each status, the actions of each press,
// gesture and turn (each leaf of a composite action), the topics of the
// refresh lists, "follow" for a follow trigger, the source of the
// sleep, and the keys of the sections, with the names that a section
// uses (module.Uses).
func (c *Config) Names() map[string]bool {
	names := map[string]bool{}
	status := func(s Status) {
		for _, r := range s.First {
			names[r.Name] = true
		}
		if s.IsSet() && s.First == nil {
			names[s.Name] = true
		}
	}
	action := func(a Action) {
		if a == nil {
			return
		}
		for _, n := range a.Names() {
			names[n] = true
		}
	}
	triggers := func(ts []Trigger) {
		for _, t := range ts {
			switch {
			case t.Topic != "":
				names[t.Topic] = true
			case t.Follow != nil:
				names[core.FollowSource] = true
			}
		}
	}
	for _, k := range c.AllKeys() {
		switch k := k.(type) {
		case *CommandKey:
			status(k.Status)
			action(k.Press)
			action(k.LongPress)
			action(k.DoubleTap)
			triggers(k.Refresh)
		}
	}
	for _, d := range c.AllDials() {
		if d != nil {
			status(d.Status)
			action(d.Turn)
			action(d.Press)
			triggers(d.Refresh)
			if d.List != nil {
				action(&d.List.Select)
				for _, it := range d.List.Live {
					status(it.Status)
				}
			}
		}
	}
	if c.Sleep.IsSet() {
		status(Status{SourceRef: c.Sleep.Source})
	}
	for _, p := range c.Pages {
		if p.When.IsSet() {
			status(Status{SourceRef: p.When.Source})
		}
	}
	if c.Strip != nil {
		for _, src := range c.Strip.Sources {
			if src.When.IsSet() {
				status(Status{SourceRef: src.When.Source})
			}
			for _, ct := range src.Controls {
				for _, b := range ct.Blocks {
					status(b.Status)
					action(b.Press)
					for _, it := range b.Items {
						status(it.Status)
					}
				}
			}
		}
	}
	for _, s := range c.Surfaces {
		hard := s.Hard
		for _, src := range s.Sources {
			hard = append(hard[:len(hard):len(hard)], src.Hard...)
			for _, it := range slices.Concat(src.Groups...) {
				if it.App != "" {
					names[it.App] = true
				}
				if b := it.Block; b != nil {
					status(b.Status)
					action(b.Press)
				}
			}
		}
		for _, h := range hard {
			action(h.Press)
			action(h.Hold)
		}
	}
	for k, v := range c.Sections {
		names[k] = true
		if u, ok := v.(module.Uses); ok {
			for _, n := range u.Uses() {
				names[n] = true
			}
		}
	}
	return names
}

// Sleep is the "sleep" object: the deck sleeps while a source has a
// state, for example {"source": "display", "state": "off"}. The core
// knows no display: the source is a module's. With no "sleep", the deck
// never sleeps. The times are in milliseconds.
type Sleep struct {
	// Source is the source to follow. Its Name is "" with no sleep.
	Source core.SourceRef
	// State is the name of the state of Source in which the deck sleeps.
	State string
	// QuietMs is how long input after a wake by the deck does nothing:
	// 0..5000 (default 250).
	QuietMs int
	// QuietGapMs: while dial turns come, the quiet lasts until this long
	// after the last turn: 0..1000 (default 100).
	QuietGapMs int
	// QuietMaxMs is the longest quiet, from the wake: QuietMs..10000
	// (default 1000).
	QuietMaxMs int
}

// IsSet tells if the deck sleeps with a source.
func (s Sleep) IsSet() bool { return s.Source.Name != "" }

// DefaultSleep gives the sleep of a config without a "sleep" object: no
// source, and the default quiet times.
func DefaultSleep() Sleep {
	return Sleep{QuietMs: 250, QuietGapMs: 100, QuietMaxMs: 1000}
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
