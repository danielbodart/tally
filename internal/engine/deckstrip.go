package engine

import (
	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/look/view"
)

// The strip takeover: the work queue (work.go) over the four panels. It
// shows the steps of a composite press of any surface: while it runs and
// shortly after it (theme.strip.progress), or else only when it failed
// (theme.strip.errors). A single action that fails shows the warn face of
// its key. A touch, a push or a turn of a dial closes the view. It comes
// back if there are still entries then, but a touch or a push closes a failure
// for good.
//
// The panels keep their views below it and show again when it goes. The
// configuration mode takes the strip: it closes the view.
//
// The surface draws the view later, and logs a drawing error: the deck
// then keeps the panels that it shows. The engine does not hear of it,
// but the view cannot stay for ever. The text of the view is plain
// (core.Plain) and the renderer drops what an SVG cannot hold, so the
// error output of a command cannot break the picture.

// stripState is the view over the strip, if one shows.
type stripState struct {
	on bool
	v  view.Strip
	// away is the press whose work queue a person closed: it comes back
	// after awayTimer.
	away      *press
	awayTimer clock.Timer
	awayGen   int
	// closed is the failed press that a person closed: it does not come back.
	closed *press
}

// The deck shows the work queue of every press, so it needs no more of its
// own ones.
var _ reporter = (*deck)(nil)

func (d *deck) began(*press)              {}
func (d *deck) ended(*press, core.Result) {}

// showWork shows the work queue: a block 2 units wide for each entry, left
// to right. With no entry, the panels show again.
func (d *deck) showWork() {
	s, w := &d.strip, &d.e.work
	if d.mode != nil || w.run != nil && (w.run == s.away || w.run == s.closed) {
		return
	}
	shown := w.shown().view
	if len(shown) == 0 {
		d.hideStrip()
		return
	}
	v := view.Strip{Title: w.run.title, Count: len(shown)}
	for i, en := range shown {
		v.Steps[i] = en.step()
	}
	d.showStrip(v)
}

// stepsAway keeps the work queue away while a person uses the strip for
// something else: until its hold time after the last touch or turn, and
// until a big view closes.
func (d *deck) stepsAway() {
	d.stopAway()
	s := &d.strip
	s.away = d.e.work.run
	g := s.awayGen
	s.awayTimer = d.e.after(d.e.holdFor(), func() {
		if g == s.awayGen && !d.big.on {
			d.stepsBack()
		}
	})
}

// stepsBack shows the work queue again, if it still has entries.
func (d *deck) stepsBack() {
	d.stopAway()
	d.strip.away = nil
	d.showWork()
}

func (d *deck) stopAway() {
	s := &d.strip
	s.awayGen++
	if s.awayTimer != nil {
		s.awayTimer.Stop()
		s.awayTimer = nil
	}
}

// showStrip shows a strip view over the four panels.
func (d *deck) showStrip(v view.Strip) {
	s := &d.strip
	s.on, s.v = true, v
	d.drawSteps()
	d.syncLaps()
}

// drawSteps draws the strip view, with the ring round the entries that run.
func (d *deck) drawSteps() {
	v := d.strip.v
	if v.Runs() {
		v.Lap = d.e.work.lap()
	}
	var f view.Frame
	for i := range view.Panels {
		p := v
		p.Part = i
		f.Panels[i] = view.Panel{Kind: view.PanelStrip, Strip: p, Last: i == view.Panels-1}
	}
	d.surface.DrawStrip(f)
}

// hideStrip takes the strip view away: the panels show again.
func (d *deck) hideStrip() {
	s := &d.strip
	if !s.on {
		return
	}
	s.on = false
	d.drawStrip()
	d.syncLaps()
}

// stripInput closes the strip view at a touch of the strip, a dial push
// or a dial turn. It comes back: see stepsAway. It tells if the event did only
// that: a touch and a push do nothing else.
func (d *deck) stripInput(kind int) bool {
	s, w := &d.strip, &d.e.work
	if kind == stripOther || d.mode != nil {
		return false
	}
	if !s.on {
		if s.away != nil && s.away == w.run {
			d.stepsAway()
		}
		return false
	}
	d.hideStrip()
	if w.failed && kind != stripTurn {
		s.closed = w.run
	} else {
		d.stepsAway()
	}
	return kind != stripTurn
}

// stripKind gives what an input does to the strip view.
func stripKind(k input.Kind) int {
	switch k {
	case input.StripTap:
		return stripTouch
	case input.DialDown:
		return stripPush
	case input.DialTurn:
		return stripTurn
	}
	return stripOther
}

const (
	stripOther = iota
	stripTouch
	stripPush
	stripTurn
)
