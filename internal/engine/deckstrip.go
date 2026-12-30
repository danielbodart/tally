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
	// q is the work queue of a press.
	q queueState
}

// queueState is the work queue of the press that shows it.
type queueState struct {
	// run is the press, or nil for none. steps are its steps, with their
	// status. ended tells that the press ended.
	run   *press
	steps []core.Step
	ended bool
	// finished gives the time when each entry ended well, by its key.
	finished map[string]time.Time
	timer    clock.Timer
	gen      int
	// failTimer closes a queue that ended with a failure after
	// theme.strip.failMs.
	failTimer clock.Timer
}

// queueEntry is one entry of the work queue: a task, or a step in no
// task.
type queueEntry struct {
	key, label, hint string
	status           view.StepStatus
	detail           string
	hidden           bool
}

// The deck is the reporter of its presses: it shows the work queue, and
// the error of a failed press, on the strip.
var _ reporter = (*deck)(nil)

// tookQueue shows the work queue of a press, in place of an older one.
func (d *deck) tookQueue(p *press) {
	d.stopQueue()
	q := &d.strip.q
	q.run, q.steps, q.ended, q.finished = p, slices.Clone(p.steps), false, map[string]time.Time{}
	d.showQueue()
}

// lostQueue closes the work queue of a press that a newer press stopped.
func (d *deck) lostQueue(p *press) {
	if d.strip.q.run == p {
		d.closeQueue()
	}
}

// stepped shows the new status of a step while the work queue of its
// press shows. A step that checks tells what it sees in r.Notice.
func (d *deck) stepped(p *press, path string, st core.StepStatus, r core.Result) {
	q := &d.strip.q
	if q.run != p {
		return
	}
	for i := range q.steps {
		if q.steps[i].Path != path {
			continue
		}
		q.steps[i].Status, q.steps[i].Reason = st, ""
		switch st {
		case core.StepChecking:
			q.steps[i].Reason = r.Notice
		case core.StepFailed:
			q.steps[i].Reason = core.Reason(r)
		}
	}
	d.showQueue()
}

// ended shows the error of a failed press, or ends the work queue of
// the press.
func (d *deck) ended(p *press, r core.Result) {
	s := &d.strip
	if s.q.run == p {
		// The queue shows each entry until its hold time ends; a failure
		// stays until an input, or for theme.strip.failMs.
		s.q.ended = true
		d.showQueue()
		if s.q.run == p && r.Failed() {
			s.q.failTimer = d.e.after(d.e.failFor(), func() {
				if s.q.run == p {
					d.closeQueue()
				}
			})
		}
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

// queueEntries gives the entries of the work queue in the order of the
// steps: a task is one entry, and a step in no task is one entry.
func (d *deck) queueEntries() []queueEntry {
	var keys []string
	groups := map[string][]core.Step{}
	labels, hints := map[string]string{}, map[string]string{}
	for _, st := range d.strip.q.steps {
		key, label := st.TaskPath, st.Task
		if key == "" {
			key, label = "step "+st.Path, st.Name
		}
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
			labels[key], hints[key] = label, st.Hint
		}
		groups[key] = append(groups[key], st)
	}
	out := make([]queueEntry, len(keys))
	for i, k := range keys {
		out[i] = queueEntry{key: k, label: labels[k], hint: hints[k]}
		out[i].status, out[i].detail, out[i].hidden = entryStatus(groups[k])
	}
	return out
}

// entryStatus gives the status of an entry from the status of its
// steps. The test of an if does no work: an entry with no work that ran
// (each step skipped, or only a test) is hidden. An entry ends well when
// all its steps end well: it is done if a step checked its effect, else
// "no check". The steps need not be alike: a command with no check and a
// wait that checks it make an entry that is done.
func entryStatus(steps []core.Step) (view.StepStatus, string, bool) {
	work, ran := 0, 0
	finished := true
	has := map[core.StepStatus]bool{}
	detail := ""
	for _, st := range steps {
		if st.Status == core.StepFailed {
			return view.StepFailed, st.Reason, false
		}
		finished = finished && st.Status.Finished()
		if st.Test {
			if st.Status == core.StepRunning {
				has[core.StepRunning] = true
			}
			continue
		}
		work++
		if st.Status != core.StepSkipped {
			ran++
		}
		has[st.Status] = true
		if st.Status == core.StepChecking && detail == "" {
			detail = st.Reason
		}
	}
	switch {
	case work == 0 || finished && ran == 0:
		return view.StepSkipped, "", true
	case finished && has[core.StepDone]:
		return view.StepDone, "", false
	case finished:
		return view.StepUnchecked, "", false
	case has[core.StepChecking]:
		return view.StepChecking, detail, false
	case has[core.StepSent], has[core.StepUnchecked]:
		return view.StepSent, "", false
	case has[core.StepRunning], has[core.StepDone]:
		return view.StepRunning, "", false
	}
	return view.StepPending, "", false
}

// endedWell tells if the status of an entry is the end of a task that
// went well: the entry goes after the hold time.
func endedWell(s view.StepStatus) bool { return s == view.StepDone || s == view.StepUnchecked }

// queueRank orders the entries that show first when more than fit: a
// failure, then the work that runs, then the work that waits, then the
// work that ended well.
func queueRank(s view.StepStatus) int {
	switch s {
	case view.StepFailed:
		return 0
	case view.StepRunning, view.StepSent, view.StepChecking:
		return 1
	case view.StepPending:
		return 2
	}
	return 3
}

// showQueue shows the work queue of the press: a block 2 units wide for
// each entry, view.BigTiles at most, left to right. An entry that ended
// well goes after the hold time; a failure stays until a touch. With
// more entries than fit, the failures, then the work that runs, then the
// work that waits take the first places, in their order, and the last
// place shows "+N". When no entry is left, the queue closes, and the
// controls show again.
func (d *deck) showQueue() {
	q := &d.strip.q
	if d.mode != nil || q.run == nil {
		return
	}
	now := d.e.now()
	hold := d.holdFor()
	var shown []queueEntry
	var next time.Time
	done, total := 0, 0
	failed, reason := false, ""
	for _, en := range d.queueEntries() {
		if en.hidden {
			continue
		}
		total++
		if endedWell(en.status) {
			done++
			at, ok := q.finished[en.key]
			if !ok {
				at = now
				q.finished[en.key] = at
			}
			end := at.Add(hold)
			if !now.Before(end) {
				continue
			}
			if next.IsZero() || end.Before(next) {
				next = end
			}
		}
		if en.status == view.StepFailed && !failed {
			failed, reason = true, en.detail
		}
		shown = append(shown, en)
	}
	q.gen++
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
	if !next.IsZero() {
		g := q.gen
		q.timer = d.e.after(next.Sub(now), func() {
			if g == q.gen {
				d.showQueue()
			}
		})
	}
	if len(shown) == 0 {
		if q.ended {
			d.stopQueue()
		}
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
		slices.SortStableFunc(order, func(a, b int) int { return queueRank(shown[a].status) - queueRank(shown[b].status) })
		keep := order[:view.BigTiles-1]
		slices.Sort(keep)
		more = len(shown) - len(keep)
		picked := make([]queueEntry, len(keep))
		for k, i := range keep {
			picked[k] = shown[i]
		}
		shown = picked
	}
	kind := view.StripProgress
	if failed && q.ended {
		kind = view.StripError
	}
	v := view.Strip{Kind: kind, Title: q.run.title, Queue: true, Done: done, Total: total, Focus: -1, Reason: reason, More: more}
	for i, en := range shown {
		v.Steps[i] = view.StripStep{Name: en.label, Status: en.status, Detail: en.detail, Hint: en.hint}
	}
	v.Count = len(shown)
	d.showStrip(v)
}

// stopQueue forgets the work queue: at its end, at a new queue, and at a
// touch that closes it.
func (d *deck) stopQueue() {
	q := &d.strip.q
	q.run, q.steps, q.ended, q.finished = nil, nil, false, nil
	q.gen++
	for _, t := range []*clock.Timer{&q.timer, &q.failTimer} {
		if *t != nil {
			(*t).Stop()
			*t = nil
		}
	}
}

// closeQueue forgets the work queue and takes its view away.
func (d *deck) closeQueue() {
	d.stopQueue()
	if d.strip.on && d.strip.v.Queue {
		d.hideStrip()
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
		d.stopQueue()
		d.hideStrip()
		return true
	case stripTurn:
		d.stopQueue()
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
