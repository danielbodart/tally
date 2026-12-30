package core

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/state"
)

// The contracts between the engine and the modules. A module gives
// sources and actions by name; the engine binds keys and dials to them.

// Env is what a source gets when it opens.
type Env struct {
	// Ctx ends when the engine stops.
	Ctx   context.Context
	Clock clock.Clock
	// Log writes one line to the log.
	Log func(string)
	// Args are the arguments of the binding, for example the argv of a
	// command status.
	Args []string
	// Report tells the result of one observation, for the failure log of
	// each slot that the source feeds. Code 0 is a success: it clears
	// the last failure. A failed status logs once per new message and
	// never warns. Report is safe from any goroutine: it posts. Call it
	// before the emit of the same observation. A failed observation
	// still emits: the default state, or what the source knows.
	Report func(Result)
}

// Source gives state. Open starts it: it emits the state at the start
// and at each change. emit is safe from any goroutine: it posts to the
// loop. A source that keeps a goroutine of its own does not count as
// work for Settle; only its posts do.
type Source interface {
	Open(env Env, emit func(state.State)) Handle
}

// Topical is a Source with natural triggers: the topics after which
// its state may change. A source that runs only at the open and at a
// refresh, such as the media source, names its topic here. A wait on
// the source refreshes it on these topics while the wait is pending. A
// source with no push and no topic has none: a wait on it polls with
// Wait.Every.
type Topical interface {
	Topics(args []string) []string
}

// Handle is an open source. Both methods run on the loop.
type Handle interface {
	// Refresh observes the source again. done (it may be nil) runs on
	// the loop after the emit of the new state.
	Refresh(done func())
	// Close stops the source. A command that runs is not killed.
	Close()
}

// Action does one thing. Do blocks until it ends; the engine runs it in
// its own goroutine, never on the loop. x runs other actions and waits
// for sources, for actions that compose.
type Action interface {
	Do(ctx context.Context, x Exec, args []string) Result
}

// Exec runs actions and waits for sources, off the loop. It is safe
// from any goroutine.
type Exec interface {
	// Run runs an action, or a composite action, and gives its result.
	Run(ctx context.Context, ref ActionRef, vars Vars) Result
	// Wait waits until a state of a source makes until true: the state
	// now, or a later one. A pending wait counts as parked, so a Settle
	// of the engine does not wait for it. It fails when ctx ends.
	Wait(ctx context.Context, ref SourceRef, until func(state.State) bool) (state.State, error)
}

// Result is what an action gave. A composite action has the results of
// its steps as Children.
type Result struct {
	// Name is the leaf for the log, for example the command as a shell
	// shows it.
	Name string
	// Code is 0 for a success.
	Code int
	// Stderr is the error output; the log shows its last line.
	Stderr string
	// State is the state that the action printed, or nil. A dial takes
	// it as its new state when its panel can read it.
	State *state.State
	// Notice is a short text for the failure face, or "".
	Notice string
	// Children are the results of the steps of all and then.
	Children []Result
	// Skipped tells that a step of then did not run, because a step
	// before it failed.
	Skipped bool
	// Unchecked tells that the action sent its command but cannot check
	// that it took effect, such as an IR code or a CEC key. The work
	// queue shows "no check" for it.
	Unchecked bool
	// Missing tells that the action cannot run on this system: no
	// module gives it (the code is then 127, as for a command that is
	// not there), or its module has no driver.
	Missing bool
}

// Failed tells if the result is a failure.
func (r Result) Failed() bool { return r.Code != 0 }

// The names of the composite actions. They are core: every engine has
// them.
const (
	// All runs its steps at the same time. Its code is the first
	// non-zero code of the steps, in their order. A failed step does
	// not stop the others.
	All = "all"
	// Then runs its steps one after the other. It stops at the first
	// failure; the later steps are Skipped.
	Then = "then"
	// WaitFor waits for a state of a source, or for a delay.
	WaitFor = "wait"
	// If tests the state of a source, and runs its first step if the
	// test holds, else its second step, if it has one. The step that does
	// not run is Skipped. Its code is the code of the step that ran.
	If = "if"
	// ExecAction is the action of a command: an argv in the config.
	// The command module gives it.
	ExecAction = "exec"
)

// The names of the sources of the core leaf forms. The command module
// gives them.
const (
	// ExecSource is a status from a command's output: an argv status.
	ExecSource = "exec"
	// FollowSource is a long-lived command: a follow trigger.
	FollowSource = "follow"
)

// ActionRef names an action and its arguments, or a composite action.
type ActionRef struct {
	Name string
	Args []string
	// Steps are the steps of All and Then; of If, the step to run if the
	// test holds and, if it has one, the step to run if it does not.
	Steps []ActionRef
	// Wait is the condition of WaitFor.
	Wait Wait
	// Test is the condition of If.
	Test Test
	// Task names a Then as one task that a person understands, such as
	// "Sky on". The work queue shows the steps of a task as one entry,
	// whatever the steps are: a command with no check and a wait that
	// checks it make one task. "" is no task.
	Task string
	// Hint, on a task, tells the user what to do while the task runs,
	// such as "Press its power button". The work queue shows it. "" is
	// no hint.
	Hint string
}

// Test is the condition of an If: the state of a source now is one of
// States, or with Not, none of them. A source with no state yet is
// waited for, with no timeout.
type Test struct {
	Source SourceRef
	States []string
	Not    bool
}

// Holds tells if a state passes the test.
func (t Test) Holds(s state.State) bool {
	return slices.Contains(t.States, s.Name) != t.Not
}

// String gives the test for a person: "if cec.power sky not on".
func (t Test) String() string {
	out := "if " + t.Source.String() + " "
	if t.Not {
		out += "not "
	}
	return out + strings.Join(t.States, "|")
}

// Names gives the names that an action uses: the name of each leaf
// action, and the source of each wait, in order. The config mounts the
// modules that give them.
func (r ActionRef) Names() []string {
	var out []string
	var walk func(r ActionRef)
	walk = func(r ActionRef) {
		switch r.Name {
		case All, Then:
			for _, s := range r.Steps {
				walk(s)
			}
		case If:
			out = append(out, r.Test.Source.Name)
			for _, s := range r.Steps {
				walk(s)
			}
		case WaitFor:
			if r.Wait.Source.Name != "" {
				out = append(out, r.Wait.Source.Name)
			}
		default:
			out = append(out, r.Name)
		}
	}
	walk(r)
	return out
}

// ExecRef gives the ref of a command.
func ExecRef(argv []string) ActionRef { return ActionRef{Name: ExecAction, Args: argv} }

// Wait is the condition of a wait step: a state of a source, or, with
// no source, a delay.
type Wait struct {
	Source SourceRef
	// State is the state name to wait for.
	State string
	// Timeout ends the wait with a failure. 0 is no timeout.
	Timeout time.Duration
	// Delay is the time of a wait with no source.
	Delay time.Duration
	// Every refreshes the source this often while the wait is pending.
	// 0 is no poll: the source is refreshed when the wait starts and on
	// its natural topics (Topical).
	Every time.Duration
	// Reason is why the wait fails at its timeout, for a person, such as
	// "did not turn on in 120 s". "" gives "timed out after ...".
	Reason string
}

// SourceRef names a source and its arguments. Two bindings with equal
// refs share one open source.
type SourceRef struct {
	Name string
	Args []string
}

// Key gives a text that is equal for equal refs, for a map.
func (r SourceRef) Key() string {
	return r.Name + "\x00" + strings.Join(r.Args, "\x00")
}

// String gives the ref for the log.
func (r SourceRef) String() string {
	if len(r.Args) == 0 {
		return r.Name
	}
	return r.Name + " " + Show(r.Args)
}

// Vars fill the arguments of an action: "{name}" becomes the value.
type Vars map[string]string

// Fill gives args with the vars filled. The vars go in the order of
// their names, one after the other: a value that holds "{step}" gets
// the step too, if "step" comes later.
func (v Vars) Fill(args []string) []string {
	if len(v) == 0 {
		return args
	}
	names := make([]string, 0, len(v))
	for k := range v {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]string, len(args))
	for i, a := range args {
		for _, k := range names {
			a = strings.ReplaceAll(a, "{"+k+"}", v[k])
		}
		out[i] = a
	}
	return out
}
