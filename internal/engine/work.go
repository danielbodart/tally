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
// surfaces, and each surface can show it.
type work struct {
	e *Engine
	// run is the press, or nil for none. steps are its steps, with their
	// status.
	run   *press
	steps []core.Step
	// ended tells that the press ended, and failed that it did not go well.
	ended, failed bool
	// finished gives the time when each entry ended well, by its key.
	finished map[string]time.Time
	// failTimer forgets a press that failed after theme.strip.failMs.
	failTimer clock.Timer
	// viewers run after each change.
	viewers []func()
}

// workEntry is one entry of the work queue: a task, or a step in no
// task.
type workEntry struct {
	key, label, hint string
	status           view.StepStatus
	detail           string
	// finished is when it ended well.
	finished time.Time
}

// take gives the queue to a press.
func (w *work) take(p *press) {
	w.stop()
	w.run, w.steps, w.ended, w.failed, w.finished = p, slices.Clone(p.steps), false, false, map[string]time.Time{}
	w.changed()
}

// stepped takes the new status of a step of a press. A step that checks
// tells what it sees in r.Notice.
func (w *work) stepped(p *press, path string, st core.StepStatus, r core.Result) {
	if w.run != p {
		return
	}
	for i := range w.steps {
		if w.steps[i].Path != path {
			continue
		}
		w.steps[i].Status, w.steps[i].Reason = st, ""
		switch st {
		case core.StepChecking:
			w.steps[i].Reason = r.Notice
		case core.StepFailed:
			w.steps[i].Reason = core.Reason(r)
		}
	}
	w.changed()
}

// end tells the result of a press. A failure stays until an input, or for
// theme.strip.failMs.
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

// clearEnded forgets a press that ended: a key press on any surface does
// it, as it clears the failure marks.
func (w *work) clearEnded() {
	if !w.ended {
		return
	}
	w.stop()
	w.run, w.steps, w.ended, w.failed, w.finished = nil, nil, false, false, nil
	w.changed()
}

func (w *work) stop() {
	if w.failTimer != nil {
		w.failTimer.Stop()
		w.failTimer = nil
	}
}

func (w *work) changed() {
	for _, en := range w.entries() {
		if _, ok := w.finished[en.key]; !ok && endedWell(en.status) {
			w.finished[en.key] = w.e.now()
		}
	}
	for _, f := range w.viewers {
		f()
	}
}

// entries gives the entries in the order of the steps: a task is one entry,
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
			out = append(out, workEntry{key: k, label: labels[k], hint: hints[k], status: status, detail: detail, finished: w.finished[k]})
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

// workRank orders the entries that show first when more than fit: a
// failure, then the work that runs, then the work that waits, then the
// work that ended well.
func workRank(s view.StepStatus) int {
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
