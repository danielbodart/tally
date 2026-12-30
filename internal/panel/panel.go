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
//   - list: the list convention (see ListSpec): the field "count", and
//     the fields "<item>.<i>", "<value>.<i>" and "<current>".
package panel

import (
	"strconv"

	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// Kind tells what a dial's LCD panel shows.
type Kind int

const (
	Blank Kind = iota
	Level
	Balance
	NowPlaying
	// List is the panel of a list dial.
	List
	// Text is fixed text: Label is the caption, then Text and Hint.
	Text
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
	// List: Label is the caption, and List names the fields.
	List ListSpec
	// Text: Label is the caption, then Text large and Hint small.
	Text, Hint string
}

// ListSpec names the fields of a list in a state. This is the list
// convention of every source that gives a list: the field "count" is
// the number of items, and for each item i, from 0, the field
// "<ItemField>.<i>" is its text and "<ValueField>.<i>" is its value. The
// field CurrentField is the index of the item now (for example the input that is
// live); a list with no such field has no item now.
type ListSpec struct {
	ItemField, ValueField, CurrentField string
}

// DefaultList is the list convention with the default field names:
// "label.<i>", "value.<i>" and "index".
var DefaultList = ListSpec{ItemField: "label", ValueField: "value", CurrentField: "index"}

// Count gives the number of items of a state: its field "count".
func (l ListSpec) Count(s state.State) int {
	n, ok := s.Num("count")
	if !ok || n < 0 {
		return 0
	}
	return int(n)
}

// Item gives the text of item i. An item with no text shows its value.
func (l ListSpec) Item(s state.State, i int) string {
	if t := s.Values[l.ItemField+"."+strconv.Itoa(i)]; t != "" {
		return t
	}
	return l.Value(s, i)
}

// Value gives the value of item i.
func (l ListSpec) Value(s state.State, i int) string {
	return s.Values[l.ValueField+"."+strconv.Itoa(i)]
}

// Current gives the index of the item now, or -1 for none.
func (l ListSpec) Current(s state.State) int {
	n, ok := s.Num(l.CurrentField)
	if !ok || n < 0 || int(n) >= l.Count(s) || n != float64(int(n)) {
		return -1
	}
	return int(n)
}

// ListView gives the view of a list panel with the cursor on item
// cursor. browsing tells that the user moved the cursor: a press then
// selects that item. A list with no items shows the state's name.
// live, if it is not nil, tells if the item with a value is live: the
// dots then mark the live items.
func ListView(p Spec, s state.State, cursor int, browsing bool, live func(value string) bool) view.List {
	l := p.List
	n := l.Count(s)
	v := view.List{Caption: p.Label, Count: n}
	if n == 0 {
		v.Empty = s.Name
		if v.Empty == "" {
			v.Empty = "no items"
		}
		return v
	}
	cursor = max(0, min(n-1, cursor))
	now := l.Current(s)
	v.Index = cursor
	v.Cur, v.CurNow = l.Item(s, cursor), cursor == now
	if cursor > 0 {
		v.Prev, v.PrevNow = l.Item(s, cursor-1), cursor-1 == now
	}
	if cursor < n-1 {
		v.Next, v.NextNow = l.Item(s, cursor+1), cursor+1 == now
	}
	v.Browsing = browsing && cursor != now
	if live != nil {
		v.HasLive = true
		v.CurLive = live(l.Value(s, cursor))
		v.PrevLive = cursor > 0 && live(l.Value(s, cursor-1))
		v.NextLive = cursor < n-1 && live(l.Value(s, cursor+1))
	}
	return v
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
	case List:
		v.Kind = view.PanelList
		v.List = ListView(p, s, p.List.Current(s), false, nil)
	case Text:
		v.Kind = view.PanelText
		v.Text = view.Text{Caption: p.Label, Text: p.Text, Hint: p.Hint}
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
