package engine

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// A press runs the action of a key, a dial, a block or a navigation step.
// The equipment is shared, so the engine runs the presses of every
// surface: it logs each step, and a newer press stops an older one.
// The steps of a composite press go to the work queue (work.go), which
// every surface can show, also with its error.

// press is a press that runs.
type press struct {
	title string
	ref   core.ActionRef
	// key is the key of the press, or nil.
	key *keyModel
	// steps are the steps of the action, with their status now.
	steps []core.Step
	// started and finished give the time when each entry of the work queue
	// started and ended, by its key.
	started, finished map[string]time.Time
	// cancel stops the press. stopped tells that a newer press did.
	cancel  func()
	stopped bool
}

// sameMoment is the time in which steps start or end together, such as the
// branches of an all. They then have the order of the config, so the order of a
// press is the same each time.
const sameMoment = 100 * time.Millisecond

// stepped takes the new status of a step. What a step that checks sees goes
// only to the log.
func (p *press) stepped(now time.Time, path string, st core.StepStatus, r core.Result) {
	for i := range p.steps {
		if p.steps[i].Path != path {
			continue
		}
		p.steps[i].Status, p.steps[i].Reason = st, ""
		if st == core.StepFailed {
			p.steps[i].Reason = core.Reason(r)
		}
	}
	note := func(at map[string]time.Time, key string) {
		if _, ok := at[key]; !ok {
			at[key] = now.Truncate(sameMoment)
		}
	}
	for _, en := range p.entries() {
		switch en.status {
		case view.StepPending:
		case view.StepRunning:
			note(p.started, en.key)
		default:
			note(p.finished, en.key)
		}
	}
}

// reporter is the surface of a press. The loop calls it.
type reporter interface {
	began(p *press)
	// ended tells the result of a press that no newer press stopped.
	ended(p *press, r core.Result)
}

// runPress runs the action of a press, and gives then its result on the
// loop. by is the surface of the press. title names the press. Each
// step of the press goes to the log.
//
// With theme.strip.progress, a composite press takes the work queue. The
// queue has one press, for all surfaces: a new press that takes it stops
// the press that took it before, if that one still runs. So the user can
// move away from a press that waits, such as for a device that does not
// come on, and a second press of the key starts its steps again. then
// gets stopped = true for a press that a newer one stopped: its end
// changes nothing that the user sees.
func (e *Engine) runPress(by reporter, title string, ref core.ActionRef, vars core.Vars, then func(r core.Result, stopped bool)) *press {
	ctx, cancel := context.WithCancel(e.ctx)
	p := &press{title: title, ref: ref, steps: core.Steps(ref, vars), started: map[string]time.Time{}, finished: map[string]time.Time{}, cancel: cancel}
	lg := &stepLog{title: title, all: ref.Composite(), names: map[string]string{}, begun: map[string]time.Time{}, sent: map[string]time.Time{}, detail: map[string]string{}}
	for _, st := range p.steps {
		lg.names[st.Path] = st.Name
	}
	if e.look.Theme.Strip.Progress && ref.Composite() {
		if old := e.work.run; old != nil && !e.work.ended {
			old.stopped = true
			old.cancel()
			e.log(old.title + ": stopped: a new press (" + title + ") took the work queue")
		}
		e.work.take(p)
	} else if e.work.failed && ref.Composite() {
		e.work.forget()
	}
	by.began(p)
	e.spawn(func() func() {
		r := e.exec.RunSteps(ctx, ref, vars, func(path string, st core.StepStatus, r core.Result) {
			e.post(func() {
				e.logStep(lg, path, st, r)
				p.stepped(e.now(), path, st, r)
				e.work.stepped(p)
			})
		})
		return func() {
			cancel()
			if !p.stopped {
				e.work.end(p, r)
				by.ended(p, r)
			}
			then(r, p.stopped)
		}
	})
	return p
}

// pressBlock runs the action of a block of the strip or of a page: a button,
// a cycle (the value after the value now) or a choice (the value of part).
// other names the press of a block with no label. who starts the line of a
// failure in the log, and failed shows the failure.
func (e *Engine) pressBlock(by reporter, b *config.Block, now state.State, has bool, part int, who, other string, failed func()) {
	name := b.Label
	if name == "" {
		name = other
	}
	var vars core.Vars
	switch b.Kind {
	case view.BlockCycle:
		vars = core.Vars{"value": nextValue(b, now, has)}
	case view.BlockChoice:
		vars = core.Vars{"value": b.Values[part].Value}
	}
	e.runPress(by, name, *b.Press, vars, func(r core.Result, stopped bool) {
		if r.Failed() && !stopped {
			e.logFailures(who+" "+name, r)
			failed()
		}
	})
}

// blockValue gives the place and the label of the value of a block now. The place
// is -1 if the block does not have the value: the label is then the value.
func blockValue(b *config.Block, now state.State, has bool) (int, string) {
	if has {
		for i, c := range b.Values {
			if c.Value == now.Name {
				return i, c.Label
			}
		}
	}
	return -1, now.Name
}

// nextValue gives the value of a cycle after the value now, or the first
// one if the value now is not known.
func nextValue(b *config.Block, now state.State, has bool) string {
	i, _ := blockValue(b, now, has)
	return b.Values[(i+1)%len(b.Values)].Value
}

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

// logStep writes one line of the action log: "Sky: cec.on projector:
// confirmed in 31.2 s". A failure is not here: the failure log of the
// press tells it.
func (e *Engine) logStep(lg *stepLog, path string, st core.StepStatus, r core.Result) {
	now := e.now()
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

// title gives the name of a slot on the strip: its label, if it is
// plain text, else its slot.
func title(label *string, slot string) string {
	if label != nil && *label != "" && !strings.Contains(*label, "{") {
		return *label
	}
	return slot
}
