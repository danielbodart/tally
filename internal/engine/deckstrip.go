package engine

import (
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/look/view"
)

// The strip takeover: a view over the four panels, for a short time.
// It shows the steps of a press (a key's press, long press or double
// tap, a dial's press, the select of a list dial):
//
//   - the error of a failed composite press (two steps or more): each
//     step with its status, the step that failed and why. A single
//     action that fails shows the warn face of its key, as before. It is
//     on by default (theme.strip.errors). It
//     goes after theme.strip.errorMs, at a touch of the strip or at a
//     dial push. A turn of a dial closes it too, and turns the dial.
//   - the work queue (work.go): the steps of a composite press of any
//     surface, while it runs and shortly after it. It is off by default
//     (theme.strip.progress). A touch, a push or a turn closes it. If the
//     press still runs, it comes back.
//
// The panels keep their views below it and show again when it goes. The
// configuration mode takes the strip: it closes the view.
//
// The surface draws the view later, and logs a drawing error: the deck
// then keeps the panels that it shows. The engine does not hear of it,
// but the view cannot stay for ever: a touch or a dial push always
// closes it, and the error view has its time. The text of the view is
// plain (core.Plain) and the renderer drops what an SVG cannot hold, so
// the error output of a command cannot break the picture.

// stripState is the view over the strip, if one shows.
type stripState struct {
	on bool
	v  view.Strip
	// timer ends the view.
	timer clock.Timer
	gen   int
	// away is the press whose work queue a person closed: it comes back
	// after awayTimer.
	away      *press
	awayTimer clock.Timer
	awayGen   int
}

// The deck is the reporter of its presses: it shows the error of a failed
// press on the strip.
var _ reporter = (*deck)(nil)

func (d *deck) began(*press) {}

// ended shows the error of a failed press of the deck, if the work queue
// does not show it.
func (d *deck) ended(p *press, r core.Result) {
	s := &d.strip
	if p.stopped || d.e.work.run == p {
		return
	}
	if r.Failed() && p.ref.Composite() && d.e.look.Theme.Strip.Errors && d.mode == nil {
		steps := core.StepsOf(p.ref, p.vars, r)
		reason := ""
		for _, st := range steps {
			if st.Status == core.StepFailed {
				reason = st.Reason
				break
			}
		}
		if reason == "" {
			// A failure with no failed step, such as a stop.
			reason = core.Reason(r)
		}
		d.showSteps(p.title, steps, reason)
		s.gen++
		g := s.gen
		s.timer = d.e.after(time.Duration(d.e.look.Theme.Strip.ErrorFor*float64(time.Millisecond)), func() {
			if g == s.gen {
				d.hideStrip()
			}
		})
	}
}

// showWork shows the work queue: a block 2 units wide for each entry, left
// to right, and "+N" in the last place for those that do not fit. With no
// entry, the panels show again.
func (d *deck) showWork() {
	s, w := &d.strip, &d.e.work
	if d.mode != nil || w.run != nil && w.run == s.away {
		return
	}
	shown := w.shown()
	if len(shown.entries) == 0 {
		if s.on && s.v.Queue {
			d.hideStrip()
		}
		return
	}
	kind := view.StripProgress
	if w.ended && w.failed {
		kind = view.StripError
	}
	v := view.Strip{Kind: kind, Title: w.run.title, Queue: true, Count: len(shown.entries), Done: shown.done, Total: shown.total,
		Focus: -1, Reason: shown.reason, More: shown.more}
	for i, en := range shown.entries {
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

// stepsBack shows the work queue again, if its press still runs or failed.
func (d *deck) stepsBack() {
	d.stopAway()
	if w := &d.e.work; w.ended && !w.failed {
		return
	}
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

// showSteps shows a strip view of steps. The focus is the first failed
// step. Only MaxStripSteps steps show: a
// focus step after them takes the last place.
func (d *deck) showSteps(title string, steps []core.Step, reason string) {
	if d.mode != nil {
		return
	}
	s := &d.strip
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	v := view.Strip{Kind: view.StripError, Title: title, Total: len(steps), Focus: -1, Reason: reason}
	for i, st := range steps {
		if i < view.MaxStripSteps {
			v.Steps[i] = view.StripStep{Name: st.Name, Status: stepStatus(st.Status)}
			v.Count++
		}
	}
	focus := -1
	for i, st := range steps {
		if st.Status == core.StepFailed {
			focus = i
			break
		}
	}
	v.Focus = focus
	if focus >= view.MaxStripSteps {
		// A focus step after the steps that show takes the last place,
		// so its name and its reason show.
		v.Focus = view.MaxStripSteps - 1
		v.Steps[v.Focus] = view.StripStep{Name: steps[focus].Name, Status: stepStatus(steps[focus].Status)}
	}
	d.showStrip(v)
}

// showStrip shows a strip view over the four panels.
func (d *deck) showStrip(v view.Strip) {
	s := &d.strip
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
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
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.on {
		return
	}
	s.on = false
	d.drawStrip()
	d.syncLaps()
}

// stripInput closes the strip view at a touch of the strip, a dial push
// or a dial turn. The work queue of a press that runs comes back: see
// stepsAway. It tells if the event did only that: a touch and a push do
// nothing else.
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
	if s.v.Queue && !w.ended {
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
