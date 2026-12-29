package engine

import (
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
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
//   - the progress of a composite press while it runs: each step
//     pending, running, done or failed. It is off by default
//     (theme.strip.progress). It goes when the action ends well, at a
//     touch or at a dial push; a failure then shows the error.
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
	// run is the press whose progress shows, and steps its steps; runs
	// counts the presses.
	run, runs int
	steps     []core.Step
	timer     clock.Timer
	gen       int
}

// press runs the action of a press, with the strip views of the theme,
// and gives then its result on the loop. title names the slot on the
// strip.
func (e *Engine) runPress(title string, ref core.ActionRef, vars core.Vars, then func(core.Result)) {
	if !e.look.Theme.Strip.Progress || !ref.Composite() {
		e.doVars(ref, vars, func(r core.Result) {
			e.endPress(0, title, ref, vars, r)
			then(r)
		})
		return
	}
	s := &e.strip
	s.runs++
	id := s.runs
	s.run, s.steps = id, core.Steps(ref, vars)
	e.showSteps(view.StripProgress, title, s.steps, "")
	e.spawn(func() func() {
		r := e.exec.RunSteps(e.ctx, ref, vars, func(path string, st core.StepStatus, _ core.Result) {
			e.post(func() { e.stepChanged(id, title, path, st) })
		})
		return func() {
			e.endPress(id, title, ref, vars, r)
			then(r)
		}
	})
}

// stepChanged shows the new status of a step, while the progress of its
// press shows.
func (e *Engine) stepChanged(id int, title, path string, st core.StepStatus) {
	s := &e.strip
	if s.run != id {
		return
	}
	for i := range s.steps {
		if s.steps[i].Path == path {
			s.steps[i].Status = st
		}
	}
	if s.on && s.v.Kind == view.StripProgress {
		e.showSteps(view.StripProgress, title, s.steps, "")
	}
}

// endPress shows the error of a failed press, or takes the progress of
// the press away.
func (e *Engine) endPress(id int, title string, ref core.ActionRef, vars core.Vars, r core.Result) {
	s := &e.strip
	// shown tells that the progress of this press shows. The progress of
	// a later press may show in its place: that one stays.
	shown := id != 0 && s.run == id
	if shown {
		s.run, s.steps = 0, nil
	}
	if r.Failed() && ref.Composite() && e.look.Theme.Strip.Errors && e.mode == nil {
		steps := core.StepsOf(ref, vars, r)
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
		e.showSteps(view.StripError, title, steps, reason)
		s.gen++
		g := s.gen
		s.timer = e.after(time.Duration(e.look.Theme.Strip.ErrorFor*float64(time.Millisecond)), func() {
			if g == s.gen {
				e.hideStrip()
			}
		})
		return
	}
	if shown && s.on && s.v.Kind == view.StripProgress {
		e.hideStrip()
	}
}

// showSteps shows a strip view of steps. The focus is the first failed
// step, else the first step that runs. Only MaxStripSteps steps show: a
// focus step after them takes the last place.
func (e *Engine) showSteps(kind view.StripKind, title string, steps []core.Step, reason string) {
	if e.mode != nil {
		return
	}
	s := &e.strip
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
	s.on, s.v = true, v
	for i := 0; i < config.DialCount; i++ {
		p := v
		p.Part = i
		e.d.Surface.DrawPanel(i, view.Panel{Kind: view.PanelStrip, Strip: p, Last: i == config.DialCount-1})
	}
}

// hideStrip takes the strip view away: the panels show again.
func (e *Engine) hideStrip() {
	s := &e.strip
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.on {
		return
	}
	s.on = false
	if e.mode != nil {
		return
	}
	for i, p := range e.panelViews {
		e.d.Surface.DrawPanel(i, p)
	}
}

// stripInput closes the strip view at a touch of the strip, a dial push
// or a dial turn. It tells if the event did only that: a touch and a
// push do nothing else.
func (e *Engine) stripInput(kind int) bool {
	if !e.strip.on || e.mode != nil {
		return false
	}
	switch kind {
	case stripTouch, stripPush:
		e.hideStrip()
		return true
	case stripTurn:
		e.hideStrip()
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

// title gives the name of a slot on the strip: its label, if it is
// plain text, else its slot.
func title(label *string, slot string) string {
	if label != nil && *label != "" && !strings.Contains(*label, "{") {
		return *label
	}
	return slot
}
