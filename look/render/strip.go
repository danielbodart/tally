package render

import (
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The strip view: one picture over the four panels, as one 800 x 100
// image. Each panel draws its part of it, so the deck needs no other
// path for it. The sizes are fixed, as the configuration mode's are: the
// text must stay easy to read.
//
// It shows the work queue (queue.go).

// stripPart is the panel Part of a strip view: the whole strip, moved
// left by the panels before it.
func (r Renderer) stripPart(s view.Strip) string {
	return r.part(s.Part, r.queueBody(s, units{s.Part * view.TileUnits, (s.Part + 1) * view.TileUnits}))
}

// Strip gives a strip view as one 800 x 100 image, for a review.
func (r Renderer) Strip(s view.Strip) string {
	w := float64(theme.LCD().Width)
	return svg(jsfmt.String(w), jsfmt.String(panelH), r.queueBody(s, all))
}
