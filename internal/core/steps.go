package core

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"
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
	// StepSkipped is a step of then after a failure, or the step of an
	// if that does not run.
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
// then with two leaves or more, or an if (its test is a step too). A
// single action, a single wait, or an all of one action is not
// composite.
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

// ifTest names the test of an If as a step of walkSteps.
const ifTest = "if.test"

func walkSteps(ref ActionRef, vars Vars, path string, leaf func(path string, ref ActionRef)) {
	switch ref.Name {
	case All, Then:
		for i, s := range ref.Steps {
			walkSteps(s, vars, childPath(path, ref.Name, i), leaf)
		}
	case If:
		// The test is the first step; the steps follow it.
		leaf(childPath(path, If, 0), ActionRef{Name: ifTest, Test: ref.Test})
		for i, s := range ref.Steps {
			walkSteps(s, vars, childPath(path, If, i+1), leaf)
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
	case ifTest:
		return Plain(ref.Test.String())
	case ExecAction:
		// A command shows as a shell shows it, as its result names it.
		return Plain(Show(vars.Fill(ref.Args)))
	}
	return Plain(leafName(ref.Name, vars.Fill(ref.Args)))
}

// StepsOf gives the leaves of an action with the status that its result
// tells.
func StepsOf(ref ActionRef, vars Vars, r Result) []Step {
	var out []Step
	var walk func(ref ActionRef, r Result, path string, skipped bool)
	walk = func(ref ActionRef, r Result, path string, skipped bool) {
		skipped = skipped || r.Skipped
		child := func(i int) Result {
			if i < len(r.Children) {
				return r.Children[i]
			}
			return Result{Skipped: true}
		}
		switch ref.Name {
		case If:
			walk(ActionRef{Name: ifTest, Test: ref.Test}, child(0), childPath(path, If, 0), skipped)
			for i, s := range ref.Steps {
				walk(s, child(i+1), childPath(path, If, i+1), skipped)
			}
			return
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
			st.Name = Plain(r.Name)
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
// error output that has text, else its notice, else "exited N". The
// text is plain (Plain).
func Reason(r Result) string {
	lines := strings.Split(r.Stderr, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(Plain(lines[i])); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(Plain(r.Notice)); s != "" {
		return s
	}
	return "exited " + strconv.Itoa(r.Code)
}

// Plain gives text that a panel can show: with no ANSI escape sequences
// (such as the colours of a command's output), no control characters (a
// tab becomes a space) and no bytes that are not UTF-8.
func Plain(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == 0x1b:
			i = escapeEnd(text, i)
			continue
		case c == '\t':
			b.WriteByte(' ')
		case c < 0x20 || c == 0x7f:
		case c < utf8.RuneSelf:
			b.WriteByte(c)
		default:
			r, n := utf8.DecodeRuneInString(text[i:])
			if r != utf8.RuneError || n > 1 {
				b.WriteString(text[i : i+n])
			}
			i += n
			continue
		}
		i++
	}
	return b.String()
}

// escapeEnd gives the index after the escape sequence at i: a CSI (ESC
// [, parameters, a final byte from @ to ~), an OSC (ESC ], ended by BEL
// or ESC \), or ESC and one more byte.
func escapeEnd(text string, i int) int {
	i++
	if i >= len(text) {
		return i
	}
	switch text[i] {
	case '[':
		for i++; i < len(text); i++ {
			if c := text[i]; c >= 0x40 && c <= 0x7e {
				return i + 1
			}
		}
		return i
	case ']':
		for i++; i < len(text); i++ {
			switch {
			case text[i] == 0x07:
				return i + 1
			case text[i] == 0x1b && i+1 < len(text) && text[i+1] == '\\':
				return i + 2
			}
		}
		return i
	}
	return i + 1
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
