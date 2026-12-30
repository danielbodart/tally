package engine

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/core"
)

// A press runs the action of a key, a dial, a block or a navigation step.
// The equipment is shared, so the engine runs the presses of every
// surface: it logs each step, and a newer press stops an older one.
// The steps of a composite press go to the work queue (work.go), which
// every surface can show. The surface of the press shows its error.

// press is a press that runs.
type press struct {
	title string
	ref   core.ActionRef
	vars  core.Vars
	// steps are the steps of the action, before the first one runs.
	steps []core.Step
	// cancel stops the press. stopped tells that a newer press did.
	cancel  func()
	stopped bool
}

// reporter is the surface of a press. The loop calls it.
type reporter interface {
	began(p *press)
	// ended tells the result of each press that began, also of one that a
	// newer press stopped (p.stopped).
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
func (e *Engine) runPress(by reporter, title string, ref core.ActionRef, vars core.Vars, then func(r core.Result, stopped bool)) {
	ctx, cancel := context.WithCancel(e.ctx)
	p := &press{title: title, ref: ref, vars: vars, steps: core.Steps(ref, vars), cancel: cancel}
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
	}
	by.began(p)
	e.spawn(func() func() {
		r := e.exec.RunSteps(ctx, ref, vars, func(path string, st core.StepStatus, r core.Result) {
			e.post(func() {
				e.logStep(lg, path, st, r)
				e.work.stepped(p, path, st, r)
			})
		})
		return func() {
			cancel()
			if !p.stopped {
				e.work.end(p, r)
			}
			by.ended(p, r)
			then(r, p.stopped)
		}
	})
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
