// Package engine decides what each key and dial shows and what it does.
// It knows nothing of the hardware: it sends views to a Surface and gets
// input events. One loop goroutine owns all state; commands run in their
// own goroutines and post their results back. Port of src/engine.ts and
// src/coalesce.ts.
package engine

import (
	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/triggers"
	"github.com/danielbodart/tally/internal/view"
)

// WarnFor is how long the failure face shows, in milliseconds.
const WarnFor = 1500

// Surface shows views. Its methods never block: it keeps the newest view
// of each key and panel and draws it when it can.
type Surface interface {
	DrawKey(i int, k view.Key)
	DrawPanel(i int, p view.Panel)
}

// ArtCache gives album covers as data URIs.
type ArtCache interface {
	// Peek gives a cover in memory. ok is false when there is none (also
	// for a URL that failed).
	Peek(url string) (uri string, ok bool)
	// Get loads a cover in the background and calls done with its URI, or
	// "" if it failed. done is posted to the engine loop.
	Get(url string, done func(uri string))
}

// Deps is everything the engine uses.
type Deps struct {
	Surface Surface
	Runner  provider.Runner
	Media   provider.Media
	// Fade gives the fade to black of an ATEM host.
	Fade     func(host string) provider.Fade
	Art      ArtCache
	Triggers triggers.Hub
	Clock    clock.Clock
	// Log writes one line to the log.
	Log func(string)
}

// Engine runs the controls of one config.
type Engine struct{}

// New makes an engine. It draws nothing until Start.
func New(cfg *config.Config, d Deps) *Engine { panic("engine.New: not implemented yet (unit U4)") }

// Start draws every key and panel, runs each status once and subscribes
// the refresh triggers.
func (e *Engine) Start() { panic("engine.Start: not implemented yet (unit U4)") }

// Feed gives the engine an input event. It never blocks and is safe from
// any goroutine.
func (e *Engine) Feed(ev input.Event) { panic("engine.Feed: not implemented yet (unit U4)") }

// Stop stops the timers and closes the ATEM connections. It waits for the
// loop to end.
func (e *Engine) Stop() { panic("engine.Stop: not implemented yet (unit U4)") }
