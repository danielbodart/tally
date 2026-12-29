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
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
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
type Status struct{ core.SourceRef }

// IsSet tells if there is a status.
func (s Status) IsSet() bool { return s.Name != "" }

// Action is what a press, a gesture or a turn runs: a command (the
// action "exec"), an action of a module, or a composite action. nil is
// none.
type Action = *core.ActionRef

// Key is one of *CommandKey, *AtemKey or *CameraKey.
//
// TODO(step 7): the atem and camera modules, and only the generic key
// stays.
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
	ID    string
	Press Action
	Gestures
	Status  Status
	Face    face.Spec
	States  face.States
	Refresh []Trigger
	// Headset tells what the key shows of the headset. The zero value
	// is nothing.
	//
	// TODO(step 8): the headset module's section.
	Headset Headset
	// Recording: while the status picks the state "live", the key tells
	// if a program records, and which one.
	//
	// TODO(step 5): the audio module's section.
	Recording bool
	// Needs maps the name of a default input of the sound server to the
	// name of an input that must be there while it is the default: the
	// real device behind a virtual input. While it is not there, the
	// key shows NO MIC. nil is no check.
	Needs map[string]string
}

// HeadsetRole tells what a key or dial does with the headset.
type HeadsetRole int

const (
	// HeadsetNone: the key or dial does not use the headset.
	HeadsetNone HeadsetRole = iota
	// HeadsetOutput is the key of the headset's audio setup. It shows
	// the battery, the Bluetooth mode and when the headset is off. Its
	// status tells if the setup is the active one: any state but
	// "default".
	HeadsetOutput
	// HeadsetMic is the mic key, or the dial of the mic. While the
	// headset's setup is active, the switch on the headset mutes and
	// unmutes the mic, and a press cannot unmute it.
	HeadsetMic
	// HeadsetMix is a dial with a balance panel: the ChatMix wheel of
	// the headset sets its position.
	HeadsetMix
)

// Headset is the "headset" object of a key or dial.
type Headset struct {
	Role HeadsetRole
	// BatteryLow and BatteryCritical are percents, for the output key:
	// at or below them, the battery shows amber or red. The defaults are
	// 25 and 12.
	BatteryLow, BatteryCritical int
	// PauseMedia, for the output key: while the headset is the active
	// setup, tally pauses the active player when the headset goes to
	// Bluetooth mode or off, and plays it again when the headset comes
	// back.
	PauseMedia bool
	// ChatRight, for the role mix: the chat is the right side of the
	// balance, not the left side.
	ChatRight bool
	// AutoSwitch, for the output key: the commands that tally runs when
	// the headset turns on (On) and off (Off). nil runs nothing.
	AutoSwitch AutoSwitch
}

// AutoSwitch is the "autoSwitch" object of the output key.
type AutoSwitch struct {
	On, Off Argv
}

// The default battery percents of the "headset" object.
const (
	DefaultBatteryLow      = 25
	DefaultBatteryCritical = 12
)

// AtemKey toggles the fade to black of a Blackmagic ATEM switcher.
type AtemKey struct {
	ID     string
	Host   string
	Face   face.Spec
	States face.States
}

// CameraKey is a camera behind a smart plug and the fade to black of
// its ATEM switcher, on one key. While the power is off, a tap turns it
// on. While it is on, a tap toggles the fade to black and a long press
// turns the power off.
type CameraKey struct {
	ID string
	// Host is the ATEM's address.
	Host string
	// Power holds the commands of the power.
	Power Power
	// Device is a part of the V4L2 name of the camera, as
	// /sys/class/video4linux/*/name gives it, such as "ATEM Mini Pro".
	// While a program uses that camera, the key shows its name. "" is
	// no check.
	Device string
	Face   face.Spec
	// States by name: "off", "unknown", "starting", "ready", "live",
	// "ftb" and "fading". Each replaces the built-in face field by field.
	States face.States
}

// Power is the "power" object of a camera key.
type Power struct {
	// On and Off turn the power on and off.
	On, Off Argv
	// Status prints "on" or "off". Other output is not known.
	Status Argv
	// Refresh runs the status again; the default is every 30 s.
	Refresh []Trigger
}

func (*CommandKey) isKey() {}
func (*AtemKey) isKey()    {}
func (*CameraKey) isKey()  {}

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
	// Headset is HeadsetMic for the dial of the mic, HeadsetMix for the
	// dial that the ChatMix wheel sets, or HeadsetNone.
	//
	// TODO(step 8): the headset module's section.
	Headset Headset
}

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
}

// KeySlot gives the slot of key i: its id, or "key i".
func (c *Config) KeySlot(i int) string {
	switch k := c.Keys[i].(type) {
	case *CommandKey:
		if k.ID != "" {
			return k.ID
		}
	case *AtemKey:
		if k.ID != "" {
			return k.ID
		}
	case *CameraKey:
		if k.ID != "" {
			return k.ID
		}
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
// sleep, and the keys of the sections. The legacy camera and headset commands use "exec".
func (c *Config) Names() map[string]bool {
	names := map[string]bool{}
	status := func(s Status) {
		if s.IsSet() {
			names[s.Name] = true
		}
	}
	var action func(a Action)
	action = func(a Action) {
		if a == nil {
			return
		}
		switch a.Name {
		case core.All, core.Then:
			for i := range a.Steps {
				action(&a.Steps[i])
			}
		case core.WaitFor:
			if a.Wait.Source.Name != "" {
				names[a.Wait.Source.Name] = true
			}
		default:
			names[a.Name] = true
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
	for _, k := range c.Keys {
		switch k := k.(type) {
		case *CommandKey:
			status(k.Status)
			action(k.Press)
			action(k.LongPress)
			action(k.DoubleTap)
			triggers(k.Refresh)
			if k.Headset.AutoSwitch.On != nil || k.Headset.AutoSwitch.Off != nil {
				names[core.ExecAction] = true
			}
		case *CameraKey:
			names[core.ExecAction] = true
			names[core.ExecSource] = true
			triggers(k.Power.Refresh)
		}
	}
	for _, d := range c.Dials {
		if d != nil {
			status(d.Status)
			action(d.Turn)
			action(d.Press)
			triggers(d.Refresh)
		}
	}
	if c.Sleep.IsSet() {
		status(Status{c.Sleep.Source})
	}
	for k := range c.Sections {
		names[k] = true
	}
	return names
}

// HeadsetKeys gives the index of the output key and of the mic key, or
// -1 for none.
func (c *Config) HeadsetKeys() (output, mic int) {
	output, mic = -1, -1
	for i, k := range c.Keys {
		if k, ok := k.(*CommandKey); ok {
			switch k.Headset.Role {
			case HeadsetOutput:
				output = i
			case HeadsetMic:
				mic = i
			}
		}
	}
	return output, mic
}

// CameraDevices gives the Device of each camera key, once each, in the
// order of the keys.
func (c *Config) CameraDevices() []string {
	var out []string
	for _, k := range c.Keys {
		if k, ok := k.(*CameraKey); ok && k.Device != "" && !contains(out, k.Device) {
			out = append(out, k.Device)
		}
	}
	return out
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

// UsesRecording tells if a key shows the programs that record.
func (c *Config) UsesRecording() bool {
	for _, k := range c.Keys {
		if k, ok := k.(*CommandKey); ok && k.Recording {
			return true
		}
	}
	return false
}

// UsesNeeds tells if a key checks that an input is there.
func (c *Config) UsesNeeds() bool {
	for _, k := range c.Keys {
		if k, ok := k.(*CommandKey); ok && len(k.Needs) > 0 {
			return true
		}
	}
	return false
}

// UsesHeadset tells if a key or a dial uses the headset.
func (c *Config) UsesHeadset() bool {
	output, _ := c.HeadsetKeys()
	return output >= 0 || c.UsesChatMix()
}

// UsesChatMix tells if a dial follows the ChatMix wheel.
func (c *Config) UsesChatMix() bool {
	for _, d := range c.Dials {
		if d != nil && d.Headset.Role == HeadsetMix {
			return true
		}
	}
	return false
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
