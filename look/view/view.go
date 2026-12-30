// Package view holds what the engine asks the deck to show: plain data,
// with no drawing. The engine makes views; render turns them into SVG.
// Every type is comparable with ==.
package view

import "github.com/danielbodart/tally/look/theme"

// The words of the work: a small closed set, for the keys and for the
// steps. Each place sets the case of the letters.
const (
	WaitingWord = "waiting"
	RunningWord = "running"
	DoneWord    = "done"
	SkippedWord = "skipped"
	FailedWord  = "failed"
)

// KeyArea is where the face goes in the key's 120 x 120 image. The face
// is Inset smaller on each side and then moved by X and Y. All else is
// black. The zero KeyArea is the full key.
type KeyArea struct {
	Inset, X, Y int
}

// Background is an image behind a face, such as an album cover: a data
// URI of a JPEG or PNG (or the sample SVG). It fills the face, cropped to
// a square, under a black overlay of this opacity (clamped to 0..1).
type Background struct {
	Image   string
	Overlay float64
}

// Face is what a key shows. An empty Label or Sub shows nothing. Tone is
// a tone name of package theme; Warn draws the failure face.
type Face struct {
	// Icon is nil for no icon. For a built-in icon it is a copy of the
	// theme icon.
	Icon       *theme.Icon
	Label, Sub string
	// SubFallback, when it is not "", shows in place of Sub when Sub is
	// too wide for one line at the size of the state word.
	SubFallback string
	Tone        string
	// HasBackground tells that Background is drawn (when not Warn).
	HasBackground bool
	Background    Background
	// Warn shows the failure face: tone idle, no background, FAILED in
	// amber and an amber border.
	Warn bool
	// Blink tells the engine to swap the tone with idle at the blink
	// rate of the theme. The renderer does not read it.
	Blink bool
	// Badge is a small mark in the top-right corner. With a badge, the
	// icon is a little smaller, so that the two do not touch.
	Badge BadgeKind
	// Battery is read with BadgeBattery. The badge shows the charge as
	// pips, and the percent follows the state word: "ACTIVE · 66%".
	Battery Battery
	// Lines, when Lines[0] is not "", is the label in two lines as given,
	// at the largest size that fits. Label is then not read.
	Lines [2]string
	// Hold is the progress of a long press or of a fade, 0 to 1. Above
	// 0, a ring traces the edge of the face clockwise from the top, to
	// Hold of the way round. 0 shows no ring.
	Hold float64
	// Reason, on a Warn face, is the word in place of FAILED: why a press
	// did nothing. A Warn face with a Reason keeps its badge.
	Reason string
	// RingTone, when it is not "", is the tone that colours the ring: the
	// target of a fade, or the tone of all that runs. Else the ring has the colour of a
	// hold (see render.RingColor).
	RingTone string
	// Accent, when it is not "", is the key's own colour ("#RRGGBB").
	// The preset of the theme tells what it does in each tone; the
	// native preset does not use it.
	Accent string
	// IconColor, when it is not "", is the colour of the icon
	// ("#RRGGBB"), over the colour of the tone.
	IconColor string
}

// Blinks tells that the face swaps its tone with idle. A failure does not.
func (f Face) Blinks() bool { return f.Blink && !f.Warn }

// BadgeKind tells which mark a face has in its top-right corner.
type BadgeKind int

const (
	BadgeNone BadgeKind = iota
	// BadgeBattery is a battery with pips: the charge of a headset.
	BadgeBattery
	// BadgeBluetooth is the Bluetooth rune.
	BadgeBluetooth
	// BadgeHeadset is a small headset.
	BadgeHeadset
	// BadgePower is the power mark: a long press turns the power off.
	BadgePower
)

// BatteryLevel tells if a battery is low.
type BatteryLevel int

const (
	BatteryOK BatteryLevel = iota
	// BatteryLow shows the battery in amber.
	BatteryLow
	// BatteryCritical shows the battery in red.
	BatteryCritical
)

// Battery is the charge of a headset.
type Battery struct {
	// Percent is 0..100.
	Percent  int
	Charging bool
	Level    BatteryLevel
}

// KeyKind tells what a key shows.
type KeyKind int

const (
	// KeyBlank is a black key with nothing on it.
	KeyBlank KeyKind = iota
	// KeyFace is a face in the key area.
	KeyFace
	// KeyCalibration is the calibration pattern in the key area.
	KeyCalibration
)

// Key is one key's image.
type Key struct {
	Kind KeyKind
	Face Face
	Area KeyArea
}

// PanelKind tells what an LCD panel shows.
type PanelKind int

const (
	PanelBlank PanelKind = iota
	PanelLevel
	PanelBalance
	PanelNowPlaying
	PanelCalibration
	// PanelWheel, PanelValue and PanelTestPattern are the panels of the
	// configuration mode.
	PanelWheel
	PanelValue
	PanelTestPattern
	// PanelTune is the colour panel of dial 4 in the Colours section.
	PanelTune
	// PanelList is the panel of a list dial.
	PanelList
	// PanelStrip is one part of a view over the whole strip.
	PanelStrip
	// PanelText is a panel of fixed text: a caption, a text and a hint.
	PanelText
	// PanelControls is a part of the controls view: the blocks of the
	// controls over the whole strip. See Controls.
	PanelControls
	// PanelBig is a part of the big view of a dial over the whole strip.
	// See Big.
	PanelBig
)

// Text is a panel of fixed text, such as the name of what a push does.
type Text struct {
	Caption, Text, Hint string
}

// Level is a level panel: a caption, a figure and a bar.
type Level struct {
	Label string
	// Value is 0..100 (not clamped); HasValue is false while not known.
	Value    float64
	HasValue bool
	Muted    bool
	// Badge shows LIVE next to the bar when not muted. MUTED shows always.
	Badge bool
	// Color is "#RRGGBB", or "" for the theme's level colour.
	Color string
}

// Balance is a balance panel between two sides.
type Balance struct {
	Left, Right string
	// Position is -100..100: > 0 lowers the right side, < 0 the left.
	Position    float64
	HasPosition bool
	// LeftColor and RightColor are "#RRGGBB", or "" for the theme's.
	LeftColor, RightColor string
}

// Track is what plays, as the now-playing panel shows it.
type Track struct {
	// Status is "playing", "paused" or "stopped".
	Status                string
	Source, Title, Artist string
	// Progress is 0..1 (more is drawn as 1); HasProgress is false when
	// not known.
	Progress    float64
	HasProgress bool
}

// NowPlaying is a now-playing panel. HasTrack is false for no player.
type NowPlaying struct {
	HasTrack bool
	Track    Track
}

// A PanelTestPattern panel has no data: it shows coloured bands from the
// panel edges and the content boxes of the layout's paddings.

// Calibration is a panel of `tally calibrate`: index 0..2 show the
// offset x, the offset y and the inset of Area; index 3 shows how to end.
type Calibration struct {
	Index int
	Area  KeyArea
}

// Wheel is a list of the configuration mode: the selected item large,
// with the items before and after it small. An empty Prev or Next shows
// nothing. A dot marks an item that holds a change.
type Wheel struct {
	Caption string
	// Index is the selected item, from 0; Count is the number of items.
	Index, Count             int
	Prev, Cur, Next          string
	PrevDot, CurDot, NextDot bool
	// PrevChip, CurChip and NextChip are a colour ("#RRGGBB") to show in
	// a small square before the item, or "" for none.
	PrevChip, CurChip, NextChip string
	// Refusal is why the last change was refused, or "". It shows in
	// place of the next item.
	Refusal string
	// Nix shows the NIX tag: the deck shows the values of the config,
	// not the edited values.
	Nix bool
}

// Tune is the colour panel of the configuration mode: the hue, the
// saturation and the lightness of a main colour, and a sample of it.
// The colours come from the theme that the panel is drawn with.
type Tune struct {
	// Color is the name of the main colour, as in theme.ColorFields().
	Color string
	// H is 0 to 360; S and L are 0 to 100. Channel is the one that a turn
	// changes: 0 for H, 1 for S, 2 for L.
	H, S, L float64
	Channel int
	Nix     bool
}

// Value is the value of one setting in the configuration mode.
type Value struct {
	Caption string
	// Value is the value with its unit, for example "17px". Amber draws
	// it in amber, not white.
	Value string
	Amber bool
	// Was is the base value, for example "was 13px", or "" when the value
	// is the base value.
	Was string
	// HasBar shows a bar: the value at Fraction (0..1) of the range, and
	// a tick at the base value, at Base (0..1).
	HasBar         bool
	Fraction, Base float64
	// Hint and Range are the bottom line, left and right.
	Hint, Range string
	// Refusal is why the last change was refused, or "". It shows in
	// place of the bottom line.
	Refusal string
	Nix     bool
}

// List is the panel of a list dial: the item at the cursor large, with
// the items before and after it small. An empty Prev or Next shows
// nothing.
type List struct {
	Caption string
	// Index is the cursor, from 0; Count is the number of items.
	Index, Count    int
	Prev, Cur, Next string
	// PrevNow, CurNow and NextNow mark the item now, such as the input
	// that the receiver has.
	PrevNow, CurNow, NextNow bool
	// HasLive tells that the dots mark the items that are live
	// (PrevLive, CurLive and NextLive), not the item now. The bar still
	// marks the item now.
	HasLive                     bool
	PrevLive, CurLive, NextLive bool
	// Browsing tells that the cursor is on another item than the item
	// now: a press selects it.
	Browsing bool
	// Empty, with a Count of 0, is the text in place of the items, such
	// as "offline".
	Empty string
}

// StripKind tells what a strip view shows.
type StripKind int

const (
	// StripProgress is the steps of a composite action while it runs.
	StripProgress StripKind = iota
	// StripError is the steps of a failed action, and why it failed.
	StripError
)

// StepStatus is the status of one step on the strip.
type StepStatus int

const (
	StepPending StepStatus = iota
	StepRunning
	StepDone
	StepFailed
	StepSkipped
	// StepUnchecked is done, but no check can prove it.
	StepUnchecked
)

// StripStep is one step of an action on the strip.
type StripStep struct {
	Name   string
	Status StepStatus
	// Detail is why a step failed.
	Detail string
	// Hint, of a task of the work queue, tells the user what to do while
	// the task runs, such as "Press its power button".
	Hint string
}

// MaxStripSteps is the most steps that a strip view holds.
const MaxStripSteps = 8

// Strip is a view over the whole strip, the four panels as one: the
// steps of an action. Each panel shows its Part of it.
type Strip struct {
	Kind StripKind
	// Title names what runs, such as the label of the key.
	Title string
	// Steps are the first Count steps (MaxStripSteps at most); Total is
	// the number of all steps.
	Steps        [MaxStripSteps]StripStep
	Count, Total int
	// Focus is the step of the bottom line: the failed step. -1 is none.
	Focus int
	// Reason is why the focus step failed.
	Reason string
	// Queue draws the steps as the work queue: a block for each step. Done
	// counts the steps that ended well, of Total.
	Queue bool
	Done  int
	// More is the number of entries of the work queue that do not fit:
	// the last place shows "+N".
	More int
	// Lap is the ring round the entries of the work queue that run, 0 to 1.
	Lap float64
	// Part is the panel, 0 to 3, that this view draws.
	Part int
}

// Runs tells that an entry of the work queue runs.
func (s Strip) Runs() bool {
	for _, st := range s.Steps[:s.Count] {
		if s.Queue && st.Status == StepRunning {
			return true
		}
	}
	return false
}

// Panel is one 200 x 100 segment of the LCD strip. Only the field of the
// Kind is read.
type Panel struct {
	Kind PanelKind
	// Last is the right-most panel: it has no separator.
	Last bool
	// Warn draws the amber failure border.
	Warn        bool
	Level       Level
	Balance     Balance
	NowPlaying  NowPlaying
	Calibration Calibration
	Wheel       Wheel
	Value       Value
	Tune        Tune
	List        List
	Strip       Strip
	Text        Text
	Controls    Controls
	Big         Big
}
