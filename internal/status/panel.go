package status

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/view"
)

// PanelView gives the view of a dial's panel. A level or balance panel
// reads stdout, the last status output. A now playing panel shows track
// (nil: no player). elapsed is the time in seconds since the status read
// track; it moves the progress of a playing track. The progress is 1 at
// most. The caller sets Last and Warn.
func PanelView(p config.Panel, stdout string, track *Track, elapsed float64) view.Panel {
	var v view.Panel
	switch p.Kind {
	case config.PanelLevel:
		value, muted, ok := ParseLevel(stdout)
		v.Kind = view.PanelLevel
		v.Level = view.Level{Label: p.Label, Value: value, HasValue: ok, Muted: muted, Badge: p.Badge, Color: p.Color}
	case config.PanelBalance:
		pos, ok := ParseBalance(stdout)
		v.Kind = view.PanelBalance
		v.Balance = view.Balance{Left: p.Left, Right: p.Right, Position: pos, HasPosition: ok,
			LeftColor: p.LeftColor, RightColor: p.RightColor}
	case config.PanelNowPlaying:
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
