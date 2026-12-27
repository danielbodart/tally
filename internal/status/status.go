// Package status turns a command's output into what its key or panel
// shows: the state's face, a level, a balance, a track. It also makes the
// faces of the media key and the ATEM key, and runs the built-in "media"
// status. Port of src/state.ts, src/media.ts and the faces of
// src/engine.ts.
package status

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/jsfmt"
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

// isSpace tells JavaScript's white space and line ends (\s, trim).
func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// OutputLines gives the output's non-empty lines, trimmed. Line 0 picks
// the state; the rest fill {1}, {2}...
func OutputLines(stdout string) []string {
	var out []string
	for _, l := range strings.Split(stdout, "\n") {
		if l = jsfmt.Trim(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var (
	hasPlaceholder = regexp.MustCompile(`\{[0-9]+\}`)
	placeholder    = regexp.MustCompile(`\{([0-9]+)\}`)
)

// fill puts the output lines in the placeholders of a template. A
// template with placeholders that gives empty text gives nil.
func fill(template *string, lines []string) *string {
	if template == nil || !hasPlaceholder.MatchString(*template) {
		return template
	}
	out := placeholder.ReplaceAllStringFunc(*template, func(m string) string {
		i, err := strconv.Atoi(m[1 : len(m)-1])
		if err != nil || i >= len(lines) {
			return ""
		}
		return lines[i]
	})
	out = jsfmt.Trim(out)
	if out == "" {
		return nil
	}
	return &out
}

// SelectFace gives the face for a status output: the key's own face, then
// the fields of the state that line 0 names, or its first word ("live 16"
// picks "live"), or else "default". A label whose placeholders are all
// empty falls back to the key's own label. A state's sub does not fall
// back: when it is empty, the face has no sub.
func SelectFace(base config.Face, states config.States, stdout string) view.Face {
	lines := OutputLines(stdout)
	var state config.Face
	found := false
	if len(lines) > 0 {
		name := lines[0]
		state, found = states.Lookup(name)
		if !found {
			word := name
			if i := strings.IndexFunc(name, isSpace); i >= 0 {
				word = name[:i]
			}
			state, found = states.Lookup(word)
		}
	}
	if !found {
		state, _ = states.Lookup("default")
	}
	label := fill(state.Label, lines)
	if label == nil {
		label = fill(base.Label, lines)
	}
	var sub *string
	if state.Sub != nil {
		sub = fill(state.Sub, lines)
	} else {
		sub = fill(base.Sub, lines)
	}
	f := view.Face{Tone: firstTone(state.Tone, base.Tone)}
	f.Icon = state.Icon
	if f.Icon == nil {
		f.Icon = base.Icon
	}
	if label != nil {
		f.Label = *label
	}
	if sub != nil {
		f.Sub = *sub
	}
	return f
}

func firstTone(tones ...string) string {
	for _, t := range tones {
		if t != "" {
			return t
		}
	}
	return "idle"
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
	lines := OutputLines(stdout)
	if len(lines) == 0 {
		return 0, false, false
	}
	m := levelRE.FindStringSubmatch(lines[0])
	if m == nil {
		return 0, false, false
	}
	word := asciiLower(m[1])
	return jsfmt.Number(m[2]), word == "muted" || word == "off", true
}

var balanceRE = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)

// ParseBalance reads a balance position and clamps it to -100..100.
func ParseBalance(stdout string) (position float64, ok bool) {
	lines := OutputLines(stdout)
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

var digits = regexp.MustCompile(`^[0-9]+$`)

func seconds(v string) (float64, bool) {
	if !digits.MatchString(v) {
		return 0, false
	}
	return jsfmt.Number(v) / 1e6, true
}

// asciiLower lowers A to Z only. For the words that the parsers look for,
// this is what JavaScript's toLowerCase gives.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// ParseTrack reads the tab-separated now-playing line: status, player,
// URL, title, artist, position (µs), length (µs), and, if there is one,
// the cover's URL. The player "playerctld" is not a player and is never
// shown. Empty output, or a status that is none of the three, means no
// player.
func ParseTrack(stdout string, hosts map[string]string) (Track, bool) {
	var line string
	for _, l := range strings.Split(stdout, "\n") {
		if jsfmt.Trim(l) != "" {
			line = l
			break
		}
	}
	if line == "" {
		return Track{}, false
	}
	var f [8]string
	for i, s := range strings.Split(line, "\t") {
		if i < len(f) {
			f[i] = jsfmt.Trim(s)
		}
	}
	player := f[1]
	if player == "playerctld" {
		player = ""
	}
	s := asciiLower(f[0])
	if s != "playing" && s != "paused" && s != "stopped" {
		return Track{}, false
	}
	t := Track{Status: s, Title: f[3], Artist: f[4], Art: f[7]}
	if site, ok := SiteName(f[2], hosts); ok {
		t.Source = site
	} else if player != "" {
		t.Source = player
	} else {
		t.Source = "Media"
	}
	t.Position, t.HasPosition = seconds(f[5])
	if l, ok := seconds(f[6]); ok && l > 0 {
		t.Length, t.HasLength = l, true
	}
	return t, true
}

// SiteName gives the site name of a URL's host: the host, or the host
// without "www." or a parent domain, in the map. The bare top level
// domain is never looked up. The host is read by WHATWG URL rules.
func SiteName(url string, hosts map[string]string) (string, bool) {
	host, ok := Hostname(url)
	if !ok || host == "" {
		return "", false
	}
	host = strings.ToLower(host)
	parts := strings.Split(strings.TrimPrefix(host, "www."), ".")
	for i := 0; i < len(parts)-1; i++ {
		if name := hosts[strings.Join(parts[i:], ".")]; name != "" {
			return name, true
		}
	}
	return "", false
}

// DefaultHosts gives a new copy of the default host map.
func DefaultHosts() map[string]string { return config.DefaultHosts() }
