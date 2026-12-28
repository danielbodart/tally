// Package provider holds the interfaces between tally and the system it
// runs on: commands, audio events, the media player, the ATEM and the
// display. The implementations are in the packages below this one, and
// only package platform knows which ones a system gets. This package has no
// implementation, except Show, a pure function that the logs use.
package provider

import (
	"context"
	"regexp"
	"strings"
)

// Result is what a command gave.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Runner runs a command (no shell) and waits for it to end. It has no
// timeout. stdin is closed. A command that cannot start gives code 127
// and the reason in Stderr.
type Runner interface {
	Run(argv []string) Result
}

// Follower runs a long-lived command and tells when its output has a new
// line. It sends one value at each (re)start and one for each chunk of
// output with at least one complete line. It starts the command again
// when it ends, after 1 s, doubling to 30 s; a run of more than 30 s
// resets the wait. The channel closes when ctx ends.
type Follower interface {
	Lines(ctx context.Context, argv []string) <-chan struct{}
}

// AudioEvents tells when a sink, a source, the server or a card is new,
// changes or goes (not streams or clients). It sends one value at each
// (re)connect to the sound server. The channel closes when ctx ends.
type AudioEvents interface {
	Changes(ctx context.Context) <-chan struct{}
}

// MediaTrack is what the active media player plays. Position and Length
// are in microseconds; -1 is not known.
type MediaTrack struct {
	// Status is "Playing", "Paused" or "Stopped", as MPRIS gives it.
	Status, Player, URL, Title, Artist, ArtURL string
	Position, Length                           int64
}

// Media is the last active media player, as playerctld follows it.
type Media interface {
	// Changes tells when the active player changes, or its playback
	// status or metadata (not on seeks). One value at each (re)connect.
	// The channel closes when ctx ends.
	Changes(ctx context.Context) <-chan struct{}
	// Now gives the active player's track. ok is false when there is no
	// player.
	Now(ctx context.Context) (t MediaTrack, ok bool, err error)
}

// FadeState is the state of an ATEM's fade to black.
type FadeState string

const (
	FadeOffline    FadeState = "offline"
	FadeLive       FadeState = "live"
	FadeBlack      FadeState = "black"
	FadeTransition FadeState = "transition"
)

// Fade is the fade to black of one ATEM switcher. It connects and
// connects again by itself.
type Fade interface {
	// States sends each change of state. The first value is FadeOffline.
	States() <-chan FadeState
	// Toggle starts an auto fade on mix effect 1. Offline, it fails with
	// "atem <host> is offline".
	Toggle(ctx context.Context) error
	// Close disconnects. States closes.
	Close() error
}

// Display tells when the monitors go off and on again.
type Display interface {
	// Changes sends true when the monitors go off, and false when they
	// come on. It sends the state at each (re)connect, and false when
	// the source of the state goes. Values that the reader did not take
	// yet merge into the newest. The channel closes when ctx ends.
	Changes(ctx context.Context) <-chan bool
}

var plain = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// Show gives a command as a shell would show it, for the log: an argument
// with other characters goes in single quotes, as
// audio-switch 'Arctis Nova 3X'.
func Show(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if plain.MatchString(a) {
			out[i] = a
		} else {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}
