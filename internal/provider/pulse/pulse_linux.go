// Package pulse tells of audio device events from PulseAudio (or
// PipeWire's pulse server), with github.com/jfreymuth/pulse. It counts
// sink, source, server and card events, not streams or clients.
package pulse

import (
	"context"

	"github.com/danielbodart/tally/internal/provider"
)

// Events is the AudioEvents of the user's sound server.
type Events struct {
	Log func(string)
}

// Changes connects, and connects again when the server goes.
func (e Events) Changes(ctx context.Context) <-chan struct{} {
	panic("pulse.Changes: not implemented yet (unit U5)")
}

var _ provider.AudioEvents = Events{}
