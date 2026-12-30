package engine

import (
	"slices"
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
//   - the work queue of a composite press: each step waiting,
//     sending, sent, checking (with what the check sees), done, failed
//     or "no check". A step is done when its effect is confirmed. It is
//     off by default (theme.strip.progress). It stays for the hold time (holdFor) after the
//     action ends well; after a failure it stays until a touch or a
//     dial push. A touch or a push closes it at any time.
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
	// closed is the press whose work queue a person closed: it does not
	// come back.
	closed *press
	// workTimer draws the work queue again when an entry goes.
	workTimer clock.Timer
	workGen   int
}

// The deck is the reporter of its presses: it shows the error of a failed
// press on the strip.
var _ reporter = (*deck)(nil)

// ended shows the error of a failed press of the deck, if the work queue
// does not show it.
func (d *deck) ended(p *press, r core.Result) {
	s := &d.strip
	if d.e.work.run == p && s.closed != p {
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
		d.showSteps(view.StripError, p.title, steps, reason)
		s.gen++
		g := s.gen
		s.timer = d.e.after(time.Duration(d.e.look.Theme.Strip.ErrorFor*float64(time.Millisecond)), func() {
			if g == s.gen {
				d.hideStrip()
			}
		})
	}
}

// showWork shows the work queue, of a press of any surface: a block 2 units
// wide for each entry, view.BigTiles at most, left to right. An entry that
// ended well goes after the hold time; a failure stays until a touch. With
// more entries than fit, the failures, then the work that runs, then the
// work that waits take the first places, in their order, and the last
// place shows "+N". When no entry is left, the queue closes, and the
// controls show again.
func (d *deck) showWork() {
	if d.mode != nil {
		return
	}
	w := &d.e.work
	d.stopWork()
	var shown []workEntry
	if w.run != nil && d.strip.closed != w.run {
		shown = w.entries()
	}
	now := d.e.now()
	var next time.Time
	done, total := 0, len(shown)
	failed, reason := false, ""
	shown = slices.DeleteFunc(shown, func(en workEntry) bool {
		if endedWell(en.status) {
			done++
			end := en.finished.Add(d.holdFor())
			if !now.Before(end) {
				return true
			}
			if next.IsZero() || end.Before(next) {
				next = end
			}
		}
		if en.status == view.StepFailed && !failed {
			failed, reason = true, en.detail
		}
		return false
	})
	if !next.IsZero() {
		g := d.strip.workGen
		d.strip.workTimer = d.e.after(next.Sub(now), func() {
			if g == d.strip.workGen {
				d.showWork()
			}
		})
	}
	if len(shown) == 0 {
		if d.strip.on && d.strip.v.Queue {
			d.hideStrip()
		}
		return
	}
	more := 0
	if len(shown) > view.BigTiles {
		order := make([]int, len(shown))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int { return workRank(shown[a].status) - workRank(shown[b].status) })
		keep := order[:view.BigTiles-1]
		slices.Sort(keep)
		more = len(shown) - len(keep)
		picked := make([]workEntry, len(keep))
		for k, i := range keep {
			picked[k] = shown[i]
		}
		shown = picked
	}
	kind := view.StripProgress
	if failed && w.ended {
		kind = view.StripError
	}
	v := view.Strip{Kind: kind, Title: w.run.title, Queue: true, Done: done, Total: total, Focus: -1, Reason: reason, More: more}
	for i, en := range shown {
		v.Steps[i] = view.StripStep{Name: en.label, Status: en.status, Detail: en.detail, Hint: en.hint}
	}
	v.Count = len(shown)
	d.showStrip(v)
}

// stopWork stops the timer of the work queue.
func (d *deck) stopWork() {
	s := &d.strip
	s.workGen++
	if s.workTimer != nil {
		s.workTimer.Stop()
		s.workTimer = nil
	}
}

// showSteps shows a strip view of steps. The focus is the first failed
// step, else the first step that runs. Only MaxStripSteps steps show: a
// focus step after them takes the last place.
func (d *deck) showSteps(kind view.StripKind, title string, steps []core.Step, reason string) {
	if d.mode != nil {
		return
	}
	s := &d.strip
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	v := view.Strip{Kind: kind, Title: title, Total: len(steps), Focus: -1, Reason: reason}
	for i, st := range steps {
		if i < view.MaxStripSteps {
			v.Steps[i] = view.StripStep{Name: st.Name, Status: view.StepStatus(st.Status)}
			v.Count++
		}
	}
	focus := -1
	for _, want := range []core.StepStatus{core.StepFailed, core.StepRunning} {
		for i := 0; i < len(steps) && focus < 0; i++ {
			if steps[i].Status == want {
				focus = i
			}
		}
	}
	v.Focus = focus
	if focus >= view.MaxStripSteps {
		// A focus step after the steps that show takes the last place,
		// so its name and its reason show.
		v.Focus = view.MaxStripSteps - 1
		v.Steps[v.Focus] = view.StripStep{Name: steps[focus].Name, Status: view.StepStatus(steps[focus].Status)}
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
}

// stripInput closes the strip view at a touch of the strip, a dial push
// or a dial turn. It tells if the event did only that: a touch and a
// push do nothing else.
func (d *deck) stripInput(kind int) bool {
	if !d.strip.on || d.mode != nil {
		return false
	}
	switch kind {
	case stripTouch, stripPush:
		// A touch closes the work queue: it does not come back.
		d.strip.closed = d.e.work.run
		d.hideStrip()
		return true
	case stripTurn:
		d.strip.closed = d.e.work.run
		d.hideStrip()
	}
	return false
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
