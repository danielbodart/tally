package core

import (
	"context"
	"strconv"
	"strings"
)

// The steps of an action: its leaves in order, with their paths and
// their status. The strip shows them: the progress of a composite action
// while it runs, and the failed step of a failed one.

// StepStatus is the status of one step.
type StepStatus int

const (
	StepPending StepStatus = iota
	StepRunning
	StepDone
	StepFailed
	// StepSkipped is a step of then after a failure.
	StepSkipped
)

// Step is one leaf of an action: a leaf action or a wait. Its Path is
// the path of Failures: "then[1]" or "then[0].all[1]"; a leaf at the top
// has the path "".
type Step struct {
	Path, Name string
	Status     StepStatus
	// Reason is why a failed step failed: the last line of its error
	// output, else its code.
	Reason string
}

// Composite tells if an action has more than one step: an all or a
// then with two leaves or more. A single action, a single wait, or an
// all of one action is not composite.
func (r ActionRef) Composite() bool {
	n := 0
	walkSteps(r, nil, "", func(string, ActionRef) { n++ })
	return n > 1
}

// Steps gives the leaves of an action, pending, with the vars filled.
func Steps(ref ActionRef, vars Vars) []Step {
	var out []Step
	walkSteps(ref, vars, "", func(path string, leaf ActionRef) {
		out = append(out, Step{Path: path, Name: leafStepName(leaf, vars)})
	})
	return out
}

func walkSteps(ref ActionRef, vars Vars, path string, leaf func(path string, ref ActionRef)) {
	switch ref.Name {
	case All, Then:
		for i, s := range ref.Steps {
			walkSteps(s, vars, childPath(path, ref.Name, i), leaf)
		}
	default:
		leaf(path, ref)
	}
}

func childPath(path, name string, i int) string {
	p := name + "[" + strconv.Itoa(i) + "]"
	if path != "" {
		p = path + "." + p
	}
	return p
}

func leafStepName(ref ActionRef, vars Vars) string {
	switch ref.Name {
	case WaitFor:
		return waitName(ref.Wait)
	case ExecAction:
		// A command shows as a shell shows it, as its result names it.
		return Show(vars.Fill(ref.Args))
	}
	return leafName(ref.Name, vars.Fill(ref.Args))
}

// StepsOf gives the leaves of an action with the status that its result
// tells.
func StepsOf(ref ActionRef, vars Vars, r Result) []Step {
	var out []Step
	var walk func(ref ActionRef, r Result, path string, skipped bool)
	walk = func(ref ActionRef, r Result, path string, skipped bool) {
		skipped = skipped || r.Skipped
		switch ref.Name {
		case All, Then:
			for i, s := range ref.Steps {
				var c Result
				if i < len(r.Children) {
					c = r.Children[i]
				} else {
					c.Skipped = true
				}
				walk(s, c, childPath(path, ref.Name, i), skipped)
			}
			return
		}
		st := Step{Path: path, Name: leafStepName(ref, vars), Status: StepDone}
		if r.Name != "" && !skipped {
			st.Name = r.Name
		}
		switch {
		case skipped:
			st.Status = StepSkipped
		case r.Failed():
			st.Status, st.Reason = StepFailed, Reason(r)
		}
		out = append(out, st)
	}
	walk(ref, r, "", false)
	return out
}

// Reason gives why a result failed, for a person: the last line of its
// error output, else its notice, else "exited N".
func Reason(r Result) string {
	if s := strings.TrimSpace(r.Stderr); s != "" {
		return s[strings.LastIndexByte(s, '\n')+1:]
	}
	if r.Notice != "" {
		return r.Notice
	}
	return "exited " + strconv.Itoa(r.Code)
}

// Progress hears the steps of an action while it runs: each leaf as it
// starts, ends or is skipped, by its path. It is called from the
// goroutines of the action.
type Progress func(path string, status StepStatus, r Result)

// RunSteps runs an action as Run does, and tells progress about each
// leaf.
func (x *Executor) RunSteps(ctx context.Context, ref ActionRef, vars Vars, progress Progress) Result {
	return x.run(ctx, ref, vars, progress, "")
}
