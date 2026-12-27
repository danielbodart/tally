// Package mpris reads the last active media player over D-Bus, with
// github.com/godbus/dbus/v5: playerctld's PlayerNames picks the player,
// and its MPRIS properties give the track.
package mpris

import (
	"context"

	"github.com/danielbodart/tally/internal/provider"
)

// Media is the Media of the user's session bus.
type Media struct {
	Log func(string)
}

// Changes tells when the active player or its track changes.
func (m *Media) Changes(ctx context.Context) <-chan struct{} {
	panic("mpris.Changes: not implemented yet (unit U5)")
}

// Now gives the active player's track.
func (m *Media) Now(ctx context.Context) (provider.MediaTrack, bool, error) {
	panic("mpris.Now: not implemented yet (unit U5)")
}

var _ provider.Media = (*Media)(nil)
