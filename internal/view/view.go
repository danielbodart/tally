// Package view holds what the engine asks the deck to show: plain data,
// with no drawing. The engine makes views; render turns them into SVG.
// Every type is comparable with ==.
package view

import "github.com/danielbodart/tally/internal/theme"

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
	Tone       string
	// HasBackground tells that Background is drawn (when not Warn).
	HasBackground bool
	Background    Background
	// Warn shows the failure face: tone idle, no background, FAILED in
	// amber and an amber border.
	Warn bool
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
)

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

// Calibration is a panel of `tally calibrate`: index 0..2 show the
// offset x, the offset y and the inset of Area; index 3 shows how to end.
type Calibration struct {
	Index int
	Area  KeyArea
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
}
