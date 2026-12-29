// Package panel is a dial's LCD panel as the config gives it, and the
// view that a status output gives it: a level, a balance or a track.
package panel

import (
	"regexp"
	"strings"

	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/view"
)

// Kind tells what a dial's LCD panel shows.
type Kind int

const (
	Blank Kind = iota
	Level
	Balance
	NowPlaying
)

// Spec is a dial's LCD panel. Only the fields of the Kind are set.
type Spec struct {
	Kind Kind
	// Level: Label, Badge, Color ("" = the theme's).
	Label string
	Badge bool
	Color string
	// Balance: Left, Right, LeftColor, RightColor ("" = the theme's).
	Left, Right, LeftColor, RightColor string
	// NowPlaying: host name to site name, the defaults with the config's.
	Hosts map[string]string
}

// Track is a parsed now-playing line.
type Track struct {
	// Status is "playing", "paused" or "stopped".
	Status string
	// Source is the site for a URL on a known host, else the player's name,
	// else "Media".
	Source, Title, Artist string
	// Position and Length are in seconds. Length is only set when > 0.
	Position, Length       float64
	HasPosition, HasLength bool
	// Art is the cover's URL, or "".
	Art string
}

// View gives the view of a dial's panel. A level or balance panel reads
// stdout, the last status output. A now playing panel shows track (nil:
// no player). elapsed is the time in seconds since the status read track;
// it moves the progress of a playing track. The progress is 1 at most.
// The caller sets Last and Warn.
func View(p Spec, stdout string, track *Track, elapsed float64) view.Panel {
	var v view.Panel
	switch p.Kind {
	case Level:
		value, muted, ok := ParseLevel(stdout)
		v.Kind = view.PanelLevel
		v.Level = view.Level{Label: p.Label, Value: value, HasValue: ok, Muted: muted, Badge: p.Badge, Color: p.Color}
	case Balance:
		pos, ok := ParseBalance(stdout)
		v.Kind = view.PanelBalance
		v.Balance = view.Balance{Left: p.Left, Right: p.Right, Position: pos, HasPosition: ok,
			LeftColor: p.LeftColor, RightColor: p.RightColor}
	case NowPlaying:
		v.Kind = view.PanelNowPlaying
		if t := track; t != nil {
			v.NowPlaying.HasTrack = true
			v.NowPlaying.Track = view.Track{Status: t.Status, Source: t.Source, Title: t.Title, Artist: t.Artist}
			if t.HasLength && t.HasPosition {
				if t.Status != "playing" {
					elapsed = 0
				}
				v.NowPlaying.Track.Progress = min(1, (t.Position+elapsed)/t.Length)
				v.NowPlaying.Track.HasProgress = true
			}
		}
	default:
		v.Kind = view.PanelBlank
	}
	return v
}

// jsSpaces is the class of JavaScript's \s.
const jsSpaces = `[\t\n\x{0b}\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// The words match in ASCII case only, as JavaScript's /i without /u.
var levelRE = regexp.MustCompile(`^(?:([lL][iI][vV][eE]|[mM][uU][tT][eE][dD]|[oO][nN]|[oO][fF][fF]|[uU][nN][mM][uU][tT][eE][dD])` +
	jsSpaces + `+)?(-?[0-9]+(?:\.[0-9]+)?)%?$`)

// ParseLevel reads "live 16", "muted 16", "16" or "16%". The words are
// live, muted, on, off and unmuted, in any case; muted and off mute. The
// value is not clamped.
func ParseLevel(stdout string) (value float64, muted bool, ok bool) {
	lines := face.OutputLines(stdout)
	if len(lines) == 0 {
		return 0, false, false
	}
	m := levelRE.FindStringSubmatch(lines[0])
	if m == nil {
		return 0, false, false
	}
	// The word has ASCII letters only, so ToLower is JavaScript's.
	word := strings.ToLower(m[1])
	return jsfmt.Number(m[2]), word == "muted" || word == "off", true
}

var balanceRE = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)

// ParseBalance reads a balance position and clamps it to -100..100.
func ParseBalance(stdout string) (position float64, ok bool) {
	lines := face.OutputLines(stdout)
	if len(lines) == 0 || !balanceRE.MatchString(lines[0]) {
		return 0, false
	}
	v := jsfmt.Number(lines[0])
	if v > 100 {
		v = 100
	}
	if v < -100 {
		v = -100
	}
	return v, true
}
