// Package surface connects the engine to a Stream Deck +: it finds and
// opens the deck, renders and sends each view, and gives input events to
// the engine. It keeps the newest image of each key and panel while no
// deck is there, and sends all of them when one comes. Port of
// src/deck.ts.
package surface

import (
	"context"
	"image"
	"image/color"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/streamdeck"
	"github.com/danielbodart/tally/internal/view"
)

// Deck is the part of *streamdeck.Deck that the surface uses.
type Deck interface {
	Info() streamdeck.Info
	Events() <-chan streamdeck.Event
	Err() error
	SetKeyJPEG(key int, jpeg []byte) error
	SetStripJPEG(r image.Rectangle, jpeg []byte) error
	FillStrip(c color.RGBA) error
	SetBrightness(percent int) error
	Close() error
}

// Opener finds and opens decks.
type Opener interface {
	List() ([]streamdeck.Info, error)
	Open(path string) (Deck, error)
}

// Surface is the engine's Surface on a deck.
type Surface struct{}

// New makes a surface. feed gets every input event; log writes one line.
func New(o Opener, r render.Renderer, rs render.Rasterizer, brightness int, feed func(input.Event), log func(string)) *Surface {
	panic("surface.New: not implemented yet (unit U5)")
}

// DrawKey keeps the newest view of a key and sends it. It never blocks.
func (s *Surface) DrawKey(i int, k view.Key) { panic("surface: not implemented yet (unit U5)") }

// DrawPanel keeps the newest view of a panel and sends it. It never blocks.
func (s *Surface) DrawPanel(i int, p view.Panel) { panic("surface: not implemented yet (unit U5)") }

// Run finds decks until ctx ends, then clears the deck and closes it.
func (s *Surface) Run(ctx context.Context) { panic("surface: not implemented yet (unit U5)") }
