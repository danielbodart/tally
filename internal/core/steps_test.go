package core

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/state"
)

type fnAction func(args []string) Result

func (f fnAction) Do(_ context.Context, _ Exec, args []string) Result { return f(args) }

func stepsExec() *Executor {
	return &Executor{Lookup: func(name string) (Action, bool) {
		switch name {
		case "ok":
			return fnAction(func([]string) Result { return Result{} }), true
		case "fail":
			return fnAction(func([]string) Result { return Result{Code: 1, Stderr: "first\nthe receiver is offline\n"} }), true
		}
		return nil, false
	}, Watch: func(SourceRef, time.Duration, func(state.State)) func() { return func() {} }}
}

var stepsRef = ActionRef{Name: Then, Steps: []ActionRef{
	{Name: "ok", Args: []string{"{v}"}},
	{Name: All, Steps: []ActionRef{{Name: "ok"}, {Name: "fail"}}},
	{Name: "ok", Args: []string{"late"}},
}}

func TestStepsAndProgressShareThePaths(t *testing.T) {
	vars := Vars{"v": "on"}
	want := []Step{
		{Path: "then[0]", Name: "ok on"},
		{Path: "then[1].all[0]", Name: "ok"},
		{Path: "then[1].all[1]", Name: "fail"},
		{Path: "then[2]", Name: "ok late"},
	}
	if got := Steps(stepsRef, vars); !reflect.DeepEqual(got, want) {
		t.Fatalf("steps %+v", got)
	}
	var mu sync.Mutex
	last := map[string]StepStatus{}
	r := stepsExec().RunSteps(context.Background(), stepsRef, vars, func(path string, s StepStatus, _ Result) {
		mu.Lock()
		defer mu.Unlock()
		last[path] = s
	})
	wantLast := map[string]StepStatus{"then[0]": StepDone, "then[1].all[0]": StepDone, "then[1].all[1]": StepFailed, "then[2]": StepSkipped}
	if !reflect.DeepEqual(last, wantLast) {
		t.Errorf("progress %v", last)
	}
	got := StepsOf(stepsRef, vars, r)
	want[0].Status, want[1].Status, want[2].Status, want[3].Status = StepDone, StepDone, StepFailed, StepSkipped
	want[2].Reason = "the receiver is offline"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("steps of the result %+v", got)
	}
}

func TestReason(t *testing.T) {
	for _, c := range []struct {
		r    Result
		want string
	}{
		{Result{Code: 2, Stderr: "a\nb\n"}, "b"},
		{Result{Code: 2, Notice: "Busy"}, "Busy"},
		{Result{Code: 3}, "exited 3"},
		// Coloured error output: the colours go, and a last line with
		// only a reset is no reason.
		{Result{Code: 1, Stderr: "\x1b[1;31merror:\x1b[0m no\tplayer\n\x1b[0m\n"}, "error: no player"},
		{Result{Code: 1, Stderr: "bad \xff\xfebyte\x07s"}, "bad bytes"},
	} {
		if got := Reason(c.r); got != c.want {
			t.Errorf("%+v: %q", c.r, got)
		}
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                      "plain",
		"\x1b[38;5;196mred\x1b[m":    "red",
		"\x1b]0;title\x07after":      "after",
		"\x1b]8;;http://x\x1b\\link": "link",
		"a\x1bcb":                    "ab",
		"cut \x1b[31":                "cut ",
		"tab\there\r\n":              "tab here",
		"ünï €":                      "ünï €",
		"bad\xc3":                    "bad",
	} {
		if got := Plain(in); got != want {
			t.Errorf("Plain(%q) = %q, want %q", in, got, want)
		}
	}
}

// A task groups its steps: each step knows the label and the path of
// its task. A step in no task has none. The test of an if is marked.
func TestStepsKnowTheirTask(t *testing.T) {
	ref := ActionRef{Name: All, Steps: []ActionRef{
		{Name: "denon.power", Args: []string{"on"}},
		{Name: Then, Task: "{who} on", Steps: []ActionRef{
			{Name: If, Test: Test{Source: SourceRef{Name: "cec.power"}, States: []string{"on"}, Not: true},
				Steps: []ActionRef{{Name: "ir.send", Args: []string{"sky", "power"}}}},
			{Name: WaitFor, Wait: Wait{Source: SourceRef{Name: "cec.power"}, State: "on"}},
		}},
	}}
	got := Steps(ref, Vars{"who": "Sky"})
	want := []Step{
		{Path: "all[0]", Name: "denon.power on"},
		{Path: "all[1].then[0].if[0]", Name: "if cec.power not on", Task: "Sky on", TaskPath: "all[1]", Test: true},
		{Path: "all[1].then[0].if[1]", Name: "ir.send sky power", Task: "Sky on", TaskPath: "all[1]"},
		{Path: "all[1].then[1]", Name: "wait cec.power on", Task: "Sky on", TaskPath: "all[1]"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	top := Steps(ActionRef{Name: Then, Task: "One", Steps: []ActionRef{{Name: "a"}, {Name: "b"}}}, nil)
	if top[0].TaskPath != "." || top[1].Task != "One" {
		t.Errorf("a task at the top: %+v", top)
	}
}
