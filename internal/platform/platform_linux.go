// Package platform builds the providers of this system. It is the only
// package that knows the concrete providers; each system has one file.
package platform

import (
	"github.com/danielbodart/tally/internal/provider"
	provatem "github.com/danielbodart/tally/internal/provider/atem"
	"github.com/danielbodart/tally/internal/provider/command"
	"github.com/danielbodart/tally/internal/provider/mpris"
	"github.com/danielbodart/tally/internal/provider/pulse"
	"github.com/danielbodart/tally/internal/surface"
)

// Set is the providers of one system.
type Set struct {
	Runner   provider.Runner
	Follower provider.Follower
	Audio    provider.AudioEvents
	Media    provider.Media
	Fade     func(host string) provider.Fade
	Decks    surface.Opener
	// Close ends the connections that the providers keep. Call it once,
	// at the end. It can be nil.
	Close func()
}

// New gives the providers of Linux: commands with os/exec, the events of
// the sound server over the PulseAudio protocol, the media players over
// MPRIS on the session bus, the ATEM over UDP and the decks over hidraw.
func New(log func(string)) Set {
	media := &mpris.Media{Log: log}
	return Set{
		Runner:   command.Runner{},
		Follower: command.Follower{Log: log},
		Audio:    pulse.Events{Log: log},
		Media:    media,
		Fade:     func(host string) provider.Fade { return provatem.New(host, log) },
		Decks:    surface.HID{},
		Close:    func() { _ = media.Close() },
	}
}
