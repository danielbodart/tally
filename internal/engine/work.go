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
// The queue is a log of the press: see shown. All entries stay until the
// press ends. Then they stay together for theme.strip.holdMs. After a failure
// they stay, with the mark of the key, until a new press with steps takes the
// queue, or the source of the key becomes live after all: a person must be able
// to read what happened. A new press takes the queue at once.
type work struct {
	e *Engine
	// run is the press, or nil for none.
	run *press
	// ended tells that the press ended, and failed that it did not go well.
	ended, failed bool
	// lapFrom is when the ring of the entries that run starts: with the ring
	// of the key.
	lapFrom time.Time
	// goTimer forgets a press that ended.
	goTimer clock.Timer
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
	w.drop()
	w.run, w.ended, w.failed = p, false, false
	w.lapFrom = w.e.now().Add(busyFrom)
	w.changed()
}

// stepped tells that a step of a press has a new status.
func (w *work) stepped(p *press) {
	if w.run == p {
		w.changed()
	}
}

// end tells the result of a press. Without theme.strip.progress, a composite
// press takes the queue only now, when it failed.
func (w *work) end(p *press, r core.Result) {
	if w.run != p {
		if !r.Failed() || !p.ref.Composite() || !w.e.look.Theme.Strip.Errors {
			return
		}
		w.drop()
		w.run = p
	}
	w.ended, w.failed = true, r.Failed()
	if !w.failed {
		w.goTimer = w.e.after(w.e.holdFor(), w.forget)
	}
	w.changed()
}

// failedOf tells that the queue shows a failed press of a key.
func (w *work) failedOf(c *keyModel) bool { return w.failed && w.run.key == c }

// forget ends the queue: no press shows.
func (w *work) forget() {
	w.drop()
	w.changed()
}

// drop lets the press go, with the failure mark of its key.
func (w *work) drop() {
	if w.goTimer != nil {
		w.goTimer.Stop()
		w.goTimer = nil
	}
	old := w.run
	w.run, w.ended, w.failed = nil, false, false
	if old != nil && old.key != nil {
		old.key.clearFailed()
	}
}

// changed shows the queue again.
func (w *work) changed() {
	for _, f := range w.viewers {
		f()
	}
}

// shownWork is what a surface shows of the queue.
type shownWork struct {
	// entries are all entries, and top is the first one in view for a surface
	// that scrolls.
	entries []workEntry
	top     int
	// view are the entries for a surface with only workPlaces places.
	view []workEntry
}

// shown gives the log of the press, none for no queue. An entry moves one
// way: from the ones that wait, through the ones that run, to the end.
//
//  1. The entries that wait: the next one is last.
//  2. The entries that run: the one that started last is first.
//  3. The entries that ended: the one that ended last is first.
//
// When not all fit, the entries that run come before a failure, then one entry
// that waits, then the ones that ended last, then the others that wait. A
// surface that scrolls cannot leave out an entry between two others: it shows
// the entries that run, and a failure only if it is near enough.
func (w *work) shown() shownWork {
	if w.run == nil {
		return shownWork{}
	}
	p := w.run
	var waits, runs, ended []workEntry
	// The next step waits beside the one that runs, so the list goes up.
	for _, en := range slices.Backward(p.entries()) {
		switch en.status {
		case view.StepPending:
			waits = append(waits, en)
		case view.StepRunning:
			runs = append(runs, en)
		default:
			ended = append(ended, en)
		}
	}
	last := func(at map[string]time.Time) func(a, b workEntry) int {
		return func(a, b workEntry) int { return at[b.key].Compare(at[a.key]) }
	}
	slices.SortStableFunc(runs, last(p.started))
	slices.SortStableFunc(ended, last(p.finished))
	out := shownWork{entries: slices.Concat(waits, runs, ended)}
	out.view = out.entries
	n := len(out.entries)
	if n <= workPlaces {
		return out
	}

	next := len(waits) - 1
	rank := func(i int) int {
		switch s := out.entries[i].status; {
		case s == view.StepRunning:
			return 0
		case s == view.StepFailed:
			return 1
		case i == next:
			return 2
		case s != view.StepPending:
			return 3
		}
		return 4 + next - i
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return rank(a) - rank(b) })
	order = order[:workPlaces]
	slices.Sort(order)
	out.view = nil
	for _, i := range order {
		out.view = append(out.view, out.entries[i])
	}

	out.top = len(waits)
	if len(waits) > 0 && len(runs) < workPlaces {
		out.top--
	}
	if f := slices.IndexFunc(out.entries, func(en workEntry) bool { return en.status == view.StepFailed }); f >= out.top+workPlaces {
		out.top = f - workPlaces + 1
		if len(runs) > 0 {
			out.top = min(out.top, len(waits))
		}
	}
	out.top = min(out.top, n-workPlaces)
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
func (p *press) entries() []workEntry {
	var keys []string
	groups := map[string][]core.Step{}
	labels, hints := map[string]string{}, map[string]string{}
	for _, st := range p.steps {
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
