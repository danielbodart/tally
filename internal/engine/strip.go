package engine

import (
	"strconv"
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
//   - the work queue of a composite press: each step waiting,
//     sending, sent, checking (with what the check sees), done, failed
//     or "no check". A step is done when its effect is confirmed. It is
//     off by default (theme.strip.progress). It stays doneFor after the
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
	// run is the press whose progress shows, and steps its steps; runs
	// counts the presses.
	run, runs int
	steps     []core.Step
	timer     clock.Timer
	gen       int
}

// doneFor is how long the work queue stays after its last step is
// confirmed, so the last tick shows.
const doneFor = 2 * time.Second

// stepLog is the action log of one press: when each step started and
// when its command went out, for the times of the log lines.
type stepLog struct {
	title string
	// all logs each step. Else only the steps that tell of a device:
	// sent, checking, confirmed and no check. So a single command, such
	// as a key of the desk, logs nothing new.
	all    bool
	names  map[string]string
	begun  map[string]time.Time
	sent   map[string]time.Time
	detail map[string]string
}

// press runs the action of a press, with the strip views of the theme,
// and gives then its result on the loop. title names the slot on the
// strip. Each step of the press goes to the log.
//
// With theme.strip.progress, a composite press shows its work queue:
// each step, and the state of its check. A step is done when its
// effect is confirmed, so the queue stays until the action ends. It
// then stays for doneFor, or, after a failure, until a touch.
func (e *Engine) runPress(title string, ref core.ActionRef, vars core.Vars, then func(core.Result)) {
	s := &e.strip
	s.runs++
	id := s.runs
	steps := core.Steps(ref, vars)
	lg := &stepLog{title: title, all: ref.Composite(), names: map[string]string{}, begun: map[string]time.Time{}, sent: map[string]time.Time{}, detail: map[string]string{}}
	for _, st := range steps {
		lg.names[st.Path] = st.Name
	}
	queue := e.look.Theme.Strip.Progress && ref.Composite()
	if queue {
		s.run, s.steps = id, steps
		e.showQueue(view.StripProgress, title, "")
	}
	e.spawn(func() func() {
		r := e.exec.RunSteps(e.ctx, ref, vars, func(path string, st core.StepStatus, r core.Result) {
			e.post(func() { e.stepChanged(id, lg, path, st, r) })
		})
		return func() {
			e.endPress(id, title, ref, vars, r)
			then(r)
		}
	})
}

// stepChanged logs the new status of a step, and shows it while the
// work queue of its press shows. A step that checks tells what it sees
// in r.Notice.
func (e *Engine) stepChanged(id int, lg *stepLog, path string, st core.StepStatus, r core.Result) {
	e.logStep(lg, path, st, r)
	s := &e.strip
	if s.run != id {
		return
	}
	for i := range s.steps {
		if s.steps[i].Path != path {
			continue
		}
		s.steps[i].Status, s.steps[i].Reason = st, ""
		switch st {
		case core.StepChecking:
			s.steps[i].Reason = r.Notice
		case core.StepFailed:
			s.steps[i].Reason = core.Reason(r)
		}
	}
	if s.on && s.v.Queue {
		e.showQueue(view.StripProgress, s.v.Title, "")
	}
}

// logStep writes one line of the action log: "Sky: cec.on projector:
// confirmed in 31.2 s". A failure is not here: the failure log of the
// press tells it.
func (e *Engine) logStep(lg *stepLog, path string, st core.StepStatus, r core.Result) {
	now := e.d.Clock.Now()
	_, sent := lg.sent[path]
	line := func(what string) {
		if lg.all || sent || st == core.StepUnchecked {
			e.log(lg.title + ": " + lg.names[path] + ": " + what)
		}
	}
	since := func(t time.Time) string {
		return strconv.FormatFloat(now.Sub(t).Seconds(), 'f', 1, 64) + " s"
	}
	switch st {
	case core.StepRunning:
		lg.begun[path] = now
	case core.StepSent:
		lg.sent[path], sent = now, true
		line("sent")
	case core.StepChecking:
		if r.Notice != "" && r.Notice != lg.detail[path] {
			line("checking: " + r.Notice)
		}
		lg.detail[path] = r.Notice
	case core.StepDone:
		if t, ok := lg.sent[path]; ok {
			line("confirmed in " + since(t))
		} else {
			line("done in " + since(lg.begun[path]))
		}
	case core.StepUnchecked:
		line("sent, no check")
	case core.StepFailed:
		// The failure log tells it, with its path and its reason: see
		// logFailures.
	case core.StepSkipped:
		line("skipped")
	}
}

// endPress shows the error of a failed press, or ends the work queue of
// the press.
func (e *Engine) endPress(id int, title string, ref core.ActionRef, vars core.Vars, r core.Result) {
	s := &e.strip
	// shown tells that the work queue of this press shows. The queue of
	// a later press may show in its place: that one stays.
	shown := id != 0 && s.run == id && s.on && s.v.Queue
	if s.run == id {
		defer func() { s.run, s.steps = 0, nil }()
	}
	if shown {
		if r.Failed() {
			// The failure stays until a touch: the steps show what
			// landed and what did not.
			reason := ""
			for _, st := range s.steps {
				if st.Status == core.StepFailed {
					reason = st.Reason
					break
				}
			}
			if reason == "" {
				reason = core.Reason(r)
			}
			e.showQueue(view.StripError, title, reason)
			return
		}
		e.showQueue(view.StripProgress, title, "")
		s.gen++
		g := s.gen
		s.timer = e.after(doneFor, func() {
			if g == s.gen {
				e.hideStrip()
			}
		})
		return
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
	}
}

// showQueue shows the work queue of the press that runs: a chip for
// each step that is not skipped. With more steps than fit, the finished
// steps collapse into one chip, "N done", and the steps after the
// room into "+N more".
func (e *Engine) showQueue(kind view.StripKind, title, reason string) {
	if e.mode != nil {
		return
	}
	var chips []view.StripStep
	done := 0
	for _, st := range e.strip.steps {
		if st.Status == core.StepSkipped {
			continue
		}
		if st.Status == core.StepDone || st.Status == core.StepUnchecked {
			done++
		}
		chips = append(chips, view.StripStep{Name: st.Name, Status: view.StepStatus(st.Status), Detail: st.Reason})
	}
	total := len(chips)
	if len(chips) > view.MaxStripSteps {
		var rest []view.StripStep
		fin := 0
		for _, c := range chips {
			if c.Status == view.StepDone || c.Status == view.StepUnchecked {
				fin++
				continue
			}
			rest = append(rest, c)
		}
		chips = rest
		if fin > 0 {
			chips = append([]view.StripStep{{Name: strconv.Itoa(fin) + " done", Status: view.StepDone}}, rest...)
		}
		if len(chips) > view.MaxStripSteps {
			more := len(chips) - (view.MaxStripSteps - 1)
			chips = append(chips[:view.MaxStripSteps-1], view.StripStep{Name: "+" + strconv.Itoa(more) + " more", Status: view.StepPending})
		}
	}
	v := view.Strip{Kind: kind, Title: title, Queue: true, Done: done, Total: total, Focus: -1, Reason: reason}
	v.Count = copy(v.Steps[:], chips)
	e.showStrip(v)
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
	e.showStrip(v)
}

// showStrip shows a strip view over the four panels.
func (e *Engine) showStrip(v view.Strip) {
	s := &e.strip
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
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
	e.drawStrip()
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
