// Package config reads the layout from one JSON file. It checks every
// field and says where a mistake is, so a bad file fails at start and not
// on a press. The schema, the messages and the order of the checks are
// those of the TypeScript tally (src/config.ts): only the first error is
// told, so the order decides which one shows.
//
// The JSON reader keeps the order of object keys: the order of the
// states decides the files of `tally render`, and the first unknown
// field decides the error.
package config

import (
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

// Error is a mistake in the config: "<path>: <message>", where the path
// starts at "config", as config.keys[0].states.a.tone. For a file that
// cannot be read or parsed, Path is the file's path.
type Error struct {
	Path, Message string
	// Short is the reason in a few words, for a 200 px panel of the
	// configuration mode. It is "" for most errors.
	Short string
}

func (e *Error) Error() string { return e.Path + ": " + e.Message }

// Argv is a command: a program and its arguments, with no shell.
type Argv []string

// TriggerKind tells what makes a status run again.
type TriggerKind int

const (
	TriggerAudio TriggerKind = iota
	TriggerPlayer
	TriggerInterval
	TriggerFollow
)

// Trigger is one entry of a refresh list.
type Trigger struct {
	Kind TriggerKind
	// Seconds is the period of an interval trigger: 0.1..86400.
	Seconds float64
	// Argv is the command of a follow trigger.
	Argv Argv
}

// Status is a status command, or the built-in "media" status. The zero
// Status is no status.
type Status struct {
	Media bool
	Argv  Argv
}

// IsSet tells if there is a status.
func (s Status) IsSet() bool { return s.Media || len(s.Argv) > 0 }

// Face is a face as the config gives it: each field may be absent. A
// state's face replaces the key's own face field by field.
type Face struct {
	// Icon is nil when absent. IconName is the built-in name, or "" for a
	// custom icon ({"d": ..., "filled": ..., "solid": ...}).
	Icon     *theme.Icon
	IconName string
	// Label and Sub are nil when absent. An empty string is present.
	Label, Sub *string
	// Tone is "" when absent, else a theme tone name.
	Tone string
	// Blink, only in a state, makes the key blink while it is in the
	// state: it swaps between the state's tone and the idle tone, at the
	// rate of the theme's blink object.
	Blink bool
	// BlinkSet tells that the state gives "blink", also as false: a
	// state of the config can then turn off the blink of a built-in
	// state.
	BlinkSet bool
}

// State is one named state of a key.
type State struct {
	Name string
	Face Face
}

// States are a key's states in the order of the file. A name that is
// twice in the file keeps its first place and its last face, as
// JavaScript's JSON.parse does.
type States []State

// Lookup gives the face of a state.
func (s States) Lookup(name string) (Face, bool) {
	for _, st := range s {
		if st.Name == name {
			return st.Face, true
		}
	}
	return Face{}, false
}

// Key is one of *CommandKey, *MediaKey, *AtemKey or *CameraKey.
type Key interface{ isKey() }

// Gestures are the optional long press and double tap of a key. A key
// with neither acts at once on key down.
type Gestures struct {
	// LongPress runs when the key is held for the theme's long press
	// time. The tap then acts on the release. nil is none.
	LongPress Argv
	// DoubleTap runs on a second tap within the theme's double-tap time.
	// A single tap then waits that time. nil is none.
	DoubleTap Argv
}

// Any tells if the key has a gesture.
func (g Gestures) Any() bool { return g.LongPress != nil || g.DoubleTap != nil }

// CommandKey runs a command on a press and shows the state its status
// command prints.
type CommandKey struct {
	Press Argv
	Gestures
	Status  Status
	Face    Face
	States  States
	Refresh []Trigger
	// Headset tells what the key shows of the headset. The zero value
	// is nothing.
	Headset Headset
	// Recording: while the status picks the state "live", the key tells
	// if a program records, and which one.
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

// MediaKey shows the last active player: its source, its state and its
// cover.
type MediaKey struct {
	Press Argv
	Gestures
	// Status is "media" when not given.
	Status Status
	Face   Face
	// States by name: "playing", "paused", "stopped" and "none".
	States States
	// Refresh is [player] when not given.
	Refresh []Trigger
	// Art shows the cover behind the face (default true).
	Art bool
	// ArtOverlay is the opacity of the black over the cover, 0..1 (default 0.55).
	ArtOverlay float64
	// Hosts maps a host name (lower case) to a site name: the defaults
	// with the config's entries added or replaced.
	Hosts map[string]string
}

// AtemKey toggles the fade to black of a Blackmagic ATEM switcher.
type AtemKey struct {
	Host   string
	Face   Face
	States States
}

// CameraKey is a camera behind a smart plug and the fade to black of
// its ATEM switcher, on one key. While the power is off, a tap turns it
// on. While it is on, a tap toggles the fade to black and a long press
// turns the power off.
type CameraKey struct {
	// Host is the ATEM's address.
	Host string
	// Power holds the commands of the power.
	Power Power
	// Device is a part of the V4L2 name of the camera, as
	// /sys/class/video4linux/*/name gives it, such as "ATEM Mini Pro".
	// While a program uses that camera, the key shows its name. "" is
	// no check.
	Device string
	Face   Face
	// States by name: "off", "unknown", "starting", "ready", "live",
	// "ftb" and "fading". Each replaces the built-in face field by field.
	States States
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
func (*MediaKey) isKey()   {}
func (*AtemKey) isKey()    {}
func (*CameraKey) isKey()  {}

// PanelKind tells what a dial's LCD panel shows.
type PanelKind int

const (
	PanelBlank PanelKind = iota
	PanelLevel
	PanelBalance
	PanelNowPlaying
)

// Panel is a dial's LCD panel. Only the fields of the Kind are set.
type Panel struct {
	Kind PanelKind
	// Level: Label, Badge, Color ("" = the theme's).
	Label string
	Badge bool
	Color string
	// Balance: Left, Right, LeftColor, RightColor ("" = the theme's).
	Left, Right, LeftColor, RightColor string
	// NowPlaying: host name to site name, the defaults with the config's.
	Hosts map[string]string
}

// Directions are the words that replace {direction} in a turn command.
type Directions struct {
	Left, Right string
}

// Dial is one dial with its LCD panel.
type Dial struct {
	// Turn may hold {direction} and {step}.
	Turn Argv
	// Directions default to down and up.
	Directions Directions
	// Step is 0..1000 (default 1).
	Step    float64
	Press   Argv
	Status  Status
	Refresh []Trigger
	Panel   Panel
	// Headset is HeadsetMic for the dial of the mic, HeadsetMix for the
	// dial that the ChatMix wheel sets, or HeadsetNone.
	Headset Headset
}

// Config is the whole layout.
type Config struct {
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
	// Sleep tells how the deck sleeps with the display.
	Sleep Sleep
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

// Sleep is the "sleep" object: the deck sleeps while the display is off.
// The times are in milliseconds.
type Sleep struct {
	// Enabled is true by default.
	Enabled bool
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

// DefaultSleep gives the sleep of a config without a "sleep" object.
func DefaultSleep() Sleep {
	return Sleep{Enabled: true, QuietMs: 250, QuietGapMs: 100, QuietMaxMs: 1000}
}
