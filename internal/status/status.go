// Package status makes the faces of the media, ATEM, camera and headset
// keys, reads a now-playing line into a track, and runs the built-in
// "media" status. The faces of a command key are in package face, the
// panels in package panel. Port of src/media.ts and the faces of
// src/engine.ts.
package status

import (
	"regexp"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/panel"
)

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
func ParseTrack(stdout string, hosts map[string]string) (panel.Track, bool) {
	var line string
	for _, l := range strings.Split(stdout, "\n") {
		if jsfmt.Trim(l) != "" {
			line = l
			break
		}
	}
	if line == "" {
		return panel.Track{}, false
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
		return panel.Track{}, false
	}
	t := panel.Track{Status: s, Title: f[3], Artist: f[4], Art: f[7]}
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
