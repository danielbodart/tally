package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
)

// warner shows the failure face for WarnFor after a failed press or
// turn. Each failure starts the time again. Status failures do not
// warn.
type warner struct {
	e      *Engine
	on     bool
	timer  clock.Timer
	gen    int
	redraw func()
}

func (w *warner) warn() {
	w.on = true
	if w.timer != nil {
		w.timer.Stop()
	}
	w.gen++
	g := w.gen
	w.timer = w.e.after(WarnFor*time.Millisecond, func() {
		if g != w.gen {
			return
		}
		w.on = false
		w.timer = nil
		w.redraw()
	})
	w.redraw()
}

func (w *warner) stop() {
	w.gen++
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
}
