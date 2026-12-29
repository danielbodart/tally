package core

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/state"
)

// ifExec is stepsExec with a source "power" in the state now.
func ifExec(now string) *Executor {
	x := stepsExec()
	x.Watch = func(_ SourceRef, _ time.Duration, fn func(state.State)) func() {
		fn(state.New(now))
		return func() {}
	}
	return x
}

var ifRef = ActionRef{Name: Then, Steps: []ActionRef{
	{Name: "ok", Args: []string{"input"}},
	{Name: If, Test: Test{Source: SourceRef{Name: "power", Args: []string{"sky"}}, States: []string{"on", "warming"}, Not: true},
		Steps: []ActionRef{{Name: "ok", Args: []string{"wake"}}, {Name: "ok", Args: []string{"keep"}}}},
}}

func TestIfRunsTheStepOfTheTest(t *testing.T) {
	for now, want := range map[string][]StepStatus{
		"standby": {StepDone, StepDone, StepDone, StepSkipped},
		"on":      {StepDone, StepDone, StepSkipped, StepDone},
	} {
		var mu sync.Mutex
		last := map[string]StepStatus{}
		r := ifExec(now).RunSteps(context.Background(), ifRef, nil, func(path string, s StepStatus, _ Result) {
			mu.Lock()
			defer mu.Unlock()
			last[path] = s
		})
		if r.Failed() {
			t.Fatalf("%s: %+v", now, r)
		}
		steps := StepsOf(ifRef, nil, r)
		paths := []string{"then[0]", "then[1].if[0]", "then[1].if[1]", "then[1].if[2]"}
		for i, st := range steps {
			if st.Path != paths[i] || st.Status != want[i] || last[st.Path] != want[i] {
				t.Errorf("%s: step %d %+v, progress %v, want %v", now, i, st, last[st.Path], want[i])
			}
		}
		if steps[1].Name != "if power sky not on|warming" {
			t.Errorf("test name %q", steps[1].Name)
		}
	}
	if !ifRef.Steps[1].Composite() {
		t.Error("an if is composite")
	}
	if got := ifRef.Names(); !reflect.DeepEqual(got, []string{"ok", "power", "ok", "ok"}) {
		t.Errorf("names %q", got)
	}
}

// With no else, a test that does not hold runs nothing; a failed step
// is the failure of the if, at its path.
func TestIfWithNoElseAndAFailure(t *testing.T) {
	ref := ActionRef{Name: If, Test: Test{Source: SourceRef{Name: "power"}, States: []string{"on"}},
		Steps: []ActionRef{{Name: "fail"}}}
	if r := ifExec("off").Run(context.Background(), ref, nil); r.Failed() || !r.Children[1].Skipped {
		t.Fatalf("off: %+v", r)
	}
	r := ifExec("on").Run(context.Background(), ref, nil)
	f := Failures(r)
	if len(f) != 1 || f[0].Path != "if[1]" || Reason(r.Children[1]) != "the receiver is offline" {
		t.Fatalf("on: %+v", f)
	}
}

// A test that cannot read its source fails; no step runs.
func TestIfWithNoSource(t *testing.T) {
	x := stepsExec()
	x.Watch = nil
	ref := ActionRef{Name: If, Test: Test{Source: SourceRef{Name: "power"}, States: []string{"on"}},
		Steps: []ActionRef{{Name: "ok"}, {Name: "ok"}}}
	r := x.Run(context.Background(), ref, nil)
	if !r.Failed() || !r.Children[1].Skipped || !r.Children[2].Skipped {
		t.Fatalf("%+v", r)
	}
	if f := Failures(r); len(f) != 1 || f[0].Path != "if[0]" {
		t.Fatalf("failures %+v", f)
	}
}
