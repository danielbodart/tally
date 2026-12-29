// Package panel is a dial's LCD panel as the config gives it, and the
// view that a state gives it: a level, a balance or a track. Each kind
// reads named fields of the state:
//
//   - level: the field "level", a number. The name "muted", or a true
//     field "muted", mutes it.
//   - balance: the field "position", a number, kept in -100..100.
//   - now-playing: the name "playing", "paused" or "stopped" (any other
//     name is no player), and the fields "source", "title", "artist",
//     "position" and "length" (in seconds).
package panel

import (
	"github.com/danielbodart/tally/internal/state"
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
}

// Track is what a now-playing panel shows.
type Track struct {
	// Status is "playing", "paused" or "stopped".
	Status string
	// Source is the site or the player, as the source names it.
	Source, Title, Artist string
	// Position and Length are in seconds. Length is only set when > 0.
	Position, Length       float64
	HasPosition, HasLength bool
}

// TrackOf reads the track of a state. ok is false for no player.
func TrackOf(s state.State) (Track, bool) {
	switch s.Name {
	case "playing", "paused", "stopped":
	default:
		return Track{}, false
	}
	t := Track{Status: s.Name, Source: s.Values["source"], Title: s.Values["title"], Artist: s.Values["artist"]}
	t.Position, t.HasPosition = s.Num("position")
	if l, ok := s.Num("length"); ok && l > 0 {
		t.Length, t.HasLength = l, true
	}
	return t, true
}

// LevelOf reads the level of a state. ok is false when the state has no
// number in "level".
func LevelOf(s state.State) (value float64, muted, ok bool) {
	value, ok = s.Num("level")
	return value, s.Name == "muted" || s.Bool("muted"), ok
}

// BalanceOf reads the position of a state, kept in -100..100. ok is
// false when the state has no number in "position".
func BalanceOf(s state.State) (position float64, ok bool) {
	v, ok := s.Num("position")
	if !ok {
		return 0, false
	}
	return max(-100, min(100, v)), true
}

// Readable tells if a panel of this kind can read the state.
func Readable(k Kind, s state.State) bool {
	switch k {
	case Level:
		_, _, ok := LevelOf(s)
		return ok
	case Balance:
		_, ok := BalanceOf(s)
		return ok
	case NowPlaying:
		_, ok := TrackOf(s)
		return ok
	}
	return false
}

// View gives the view of a dial's panel for a state. elapsed is the
// time in seconds since the state came; it moves the progress of a
// playing track. The progress is 1 at most. The caller sets Last and
// Warn.
func View(p Spec, s state.State, elapsed float64) view.Panel {
	var v view.Panel
	switch p.Kind {
	case Level:
		value, muted, ok := LevelOf(s)
		v.Kind = view.PanelLevel
		v.Level = view.Level{Label: p.Label, Value: value, HasValue: ok, Muted: muted && ok, Badge: p.Badge, Color: p.Color}
	case Balance:
		pos, ok := BalanceOf(s)
		v.Kind = view.PanelBalance
		v.Balance = view.Balance{Left: p.Left, Right: p.Right, Position: pos, HasPosition: ok,
			LeftColor: p.LeftColor, RightColor: p.RightColor}
	case NowPlaying:
		v.Kind = view.PanelNowPlaying
		if t, ok := TrackOf(s); ok {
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
