// Package triggers tells a control when to run its status again: on audio
// events, on player changes, on an interval, or on a line of a follow
// command. A source is shared by every control that follows it, and its
// fires are debounced by 50 ms. Port of src/triggers.ts.
package triggers

import (
	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
)

// Debounce is the quiet time after the last event of a burst before the
// listeners run.
const Debounce = 50 // milliseconds

// Hub subscribes listeners to triggers.
type Hub interface {
	// On calls fn when the trigger fires. fn runs through the post
	// function given to New (on the engine loop).
	On(t config.Trigger, fn func())
	// Stop ends every source and timer.
	Stop()
}

// New gives a Hub over the sources. post must not block.
func New(a provider.AudioEvents, m provider.Media, f provider.Follower, clk clock.Clock, post func(func())) Hub {
	panic("triggers.New: not implemented yet (unit U4)")
}
