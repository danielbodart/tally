// Package status turns a command's output into what its key or panel
// shows: the state's face, a level, a balance, a track. It also makes the
// faces of the media key and the ATEM key. Port of src/state.ts and the
// face parts of src/media.ts and src/engine.ts.
package status

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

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

// OutputLines gives the output's non-empty lines, trimmed.
func OutputLines(stdout string) []string { panic("status.OutputLines: not implemented yet (unit U4)") }

// SelectFace gives the face for a status output: the key's own face, then
// the fields of the state that line 0 names, or its first word, or else
// "default".
func SelectFace(base config.Face, states config.States, stdout string) view.Face {
	panic("status.SelectFace: not implemented yet (unit U4)")
}

// ParseLevel reads "live 16", "muted 16", "16" or "16%".
func ParseLevel(stdout string) (value float64, muted bool, ok bool) {
	panic("status.ParseLevel: not implemented yet (unit U4)")
}

// ParseBalance reads a balance position and clamps it to -100..100.
func ParseBalance(stdout string) (position float64, ok bool) {
	panic("status.ParseBalance: not implemented yet (unit U4)")
}

// ParseTrack reads the tab-separated now-playing line.
func ParseTrack(stdout string, hosts map[string]string) (Track, bool) {
	panic("status.ParseTrack: not implemented yet (unit U4)")
}

// SiteName gives the site name of a URL's host, by WHATWG URL rules.
func SiteName(url string, hosts map[string]string) (string, bool) {
	panic("status.SiteName: not implemented yet (unit U4)")
}

// DefaultHosts gives a new copy of the default host map.
func DefaultHosts() map[string]string { panic("status.DefaultHosts: not implemented yet (unit U4)") }

// MediaLine makes the 8-field tab line of the built-in "media" status from
// a native track, as playerctl's format gave it.
func MediaLine(t provider.MediaTrack) string {
	panic("status.MediaLine: not implemented yet (unit U4)")
}

// MediaFace gives the media key's face for a track (nil: no player) and a
// cover data URI ("" for none).
func MediaFace(key *config.MediaKey, track *Track, cover string) view.Face {
	panic("status.MediaFace: not implemented yet (unit U4)")
}

// AtemFace gives the ATEM key's face for a fade state.
func AtemFace(key *config.AtemKey, state provider.FadeState) view.Face {
	panic("status.AtemFace: not implemented yet (unit U4)")
}
