// Package platform builds the providers of this system. It is the only
// package that knows the concrete providers; each system has one file.
package platform

import (
	"github.com/danielbodart/tally/internal/provider"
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
}

// New gives the providers of Linux.
func New(log func(string)) Set { panic("platform.New: not implemented yet (unit U6)") }
