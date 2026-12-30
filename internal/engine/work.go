package engine

import (
	"slices"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/look/view"
)

// work is the work queue: the composite press that runs, or the last one
// that ran. The equipment is shared, so the queue has one press for all
// surfaces. It also has one life: which entries show, in which order, and
// when they go. A surface only lays them out: the deck side by side over
// its strip, a player as the rows of a page.
//
// An entry shows from the start of the press. One that ended well goes
// theme.strip.holdMs after its end, while the others stay. A failure stays
// until an input, or for theme.strip.failMs. When no entry is left, the
// queue forgets the press. A new press takes the queue at once.
type work struct {
	e *Engine
	// run is the press, or nil for none. steps are its steps, with their
	// status.
	run   *press
	steps []core.Step
	// ended tells that the press ended, and failed that it did not go well.
	ended, failed bool
	// lapFrom is when the ring of the entries that run starts: with the ring
	// of the key.
	lapFrom time.Time
	// finished gives the time when each entry ended well, by its key.
	finished map[string]time.Time
	// failTimer forgets a press that failed after theme.strip.failMs, and
	// goTimer takes the next entry away.
	failTimer, goTimer clock.Timer
	// gen drops a goTimer of an older change.
	gen int
	// viewers run after each change.
	viewers []func()
}

// workEntry is one entry of the work queue: a task, or a step in no
// task.
type workEntry struct {
	key, label, hint string
	status           view.StepStatus
	// detail is why it failed.
	detail string
}

// workPlaces is how many entries a surface shows at once: the strip has room
// for so many blocks, and the screen of a player for so many rows.
const workPlaces = view.BigTiles

// take gives the queue to a press.
func (w *work) take(p *press) {
	w.stop()
	w.run, w.steps, w.ended, w.failed, w.finished = p, slices.Clone(p.steps), false, false, map[string]time.Time{}
	w.lapFrom = w.e.now().Add(busyFrom)
	w.changed()
}

// stepped takes the new status of a step of a press. What a step that checks
// sees goes only to the log.
func (w *work) stepped(p *press, path string, st core.StepStatus, r core.Result) {
	if w.run != p {
		return
	}
	for i := range w.steps {
		if w.steps[i].Path != path {
			continue
		}
		w.steps[i].Status, w.steps[i].Reason = st, ""
		if st == core.StepFailed {
			w.steps[i].Reason = core.Reason(r)
		}
	}
	w.changed()
}

// end tells the result of a press.
func (w *work) end(p *press, r core.Result) {
	if w.run != p {
		return
	}
	w.ended, w.failed = true, r.Failed()
	if w.failed {
		w.failTimer = w.e.after(w.e.failFor(), w.clearEnded)
	}
	w.changed()
}

// clearEnded forgets a press that ended: an input on any surface does it, as
// it clears the failure marks.
func (w *work) clearEnded() {
	if w.ended {
		w.forget()
		w.changed()
	}
}

func (w *work) forget() {
	w.stop()
	w.run, w.steps, w.ended, w.failed, w.finished = nil, nil, false, false, nil
}

func (w *work) stop() {
	if w.failTimer != nil {
		w.failTimer.Stop()
		w.failTimer = nil
	}
	w.stopGo()
}

func (w *work) stopGo() {
	w.gen++
	if w.goTimer != nil {
		w.goTimer.Stop()
		w.goTimer = nil
	}
}

// gone tells that an entry ended well so long ago that it does not show. It
// notes the time of an entry that just ended. at is when the entry goes, or
// zero for one that stays.
func (w *work) gone(en workEntry) (at time.Time, gone bool) {
	if !endedWell(en.status) {
		return time.Time{}, false
	}
	now := w.e.now()
	if _, ok := w.finished[en.key]; !ok {
		w.finished[en.key] = now
	}
	at = w.finished[en.key].Add(w.e.holdFor())
	return at, !now.Before(at)
}

// changed shows the queue again, now and when the next entry goes.
func (w *work) changed() {
	w.stopGo()
	var next time.Time
	left := 0
	for _, en := range w.entries() {
		at, gone := w.gone(en)
		if gone {
			continue
		}
		left++
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	if w.ended && left == 0 {
		w.forget()
	}
	if !next.IsZero() {
		g := w.gen
		w.goTimer = w.e.after(next.Sub(w.e.now()), func() {
			if g == w.gen {
				w.changed()
			}
		})
	}
	for _, f := range w.viewers {
		f()
	}
}

// shownWork is what a surface shows of the queue.
type shownWork struct {
	// entries are workPlaces at most, in the order of the steps. more counts
	// the ones that do not fit: they need the last place.
	entries []workEntry
	more    int
	// done counts the entries of total that ended well.
	done, total int
	// reason is why the first one failed.
	reason string
}

// shown gives the entries to show, none for no queue. When not all fit, the
// failures, then the work that runs, then the work that waits have a place
// before the work that ended well.
func (w *work) shown() shownWork {
	all := w.entries()
	out := shownWork{total: len(all)}
	for _, en := range all {
		if endedWell(en.status) {
			out.done++
		}
		if _, gone := w.gone(en); gone {
			continue
		}
		if out.reason == "" {
			out.reason = en.detail
		}
		out.entries = append(out.entries, en)
	}
	if n := len(out.entries); n > workPlaces {
		keep := make([]int, n)
		for i := range keep {
			keep[i] = i
		}
		slices.SortStableFunc(keep, func(a, b int) int { return workRank(out.entries[a].status) - workRank(out.entries[b].status) })
		keep = keep[:workPlaces-1]
		slices.Sort(keep)
		picked := make([]workEntry, len(keep))
		for k, i := range keep {
			picked[k] = out.entries[i]
		}
		out.entries, out.more = picked, n-len(keep)
	}
	return out
}

// step gives an entry as a surface shows it.
func (en workEntry) step() view.StripStep {
	return view.StripStep{Name: en.label, Status: en.status, Detail: en.detail, Hint: en.hint}
}

// lap gives the ring of the entries that run.
func (w *work) lap() float64 {
	d := w.e.now().Sub(w.lapFrom)
	if d < 0 {
		return 0
	}
	return lapAt(d)
}

// entries gives all entries in the order of the steps: a task is one entry,
// and a step in no task is one entry. An entry with no work is not there.
func (w *work) entries() []workEntry {
	var keys []string
	groups := map[string][]core.Step{}
	labels, hints := map[string]string{}, map[string]string{}
	for _, st := range w.steps {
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
	var out []workEntry
	for _, k := range keys {
		if status, detail, hidden := entryStatus(groups[k]); !hidden {
			out = append(out, workEntry{key: k, label: labels[k], hint: hints[k], status: status, detail: detail})
		}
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
	}
	switch {
	case work == 0 || finished && ran == 0:
		return view.StepSkipped, "", true
	case finished && has[core.StepDone]:
		return view.StepDone, "", false
	case finished:
		return view.StepUnchecked, "", false
	case has[core.StepRunning], has[core.StepSent], has[core.StepChecking], has[core.StepDone], has[core.StepUnchecked]:
		return view.StepRunning, "", false
	}
	return view.StepPending, "", false
}

// stepStatus gives the status of one step.
func stepStatus(s core.StepStatus) view.StepStatus {
	switch s {
	case core.StepPending:
		return view.StepPending
	case core.StepDone:
		return view.StepDone
	case core.StepFailed:
		return view.StepFailed
	case core.StepSkipped:
		return view.StepSkipped
	case core.StepUnchecked:
		return view.StepUnchecked
	}
	return view.StepRunning
}

// endedWell tells if the status of an entry is the end of a task that
// went well: the entry goes after the hold time.
func endedWell(s view.StepStatus) bool { return s == view.StepDone || s == view.StepUnchecked }

// workRank orders the entries that show first when more than fit: a
// failure, then the work that runs, then the work that waits, then the
// work that ended well.
func workRank(s view.StepStatus) int {
	switch s {
	case view.StepFailed:
		return 0
	case view.StepRunning:
		return 1
	case view.StepPending:
		return 2
	}
	return 3
}
