package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/state"
)

// Executor is the Exec of an engine. It runs the leaf actions that
// Lookup gives, and the composite actions All, Then and WaitFor itself.
// All of its methods are safe from any goroutine. The hooks let the
// engine count the work, so that Settle sees it.
type Executor struct {
	// Lookup gives a named action. It must be safe from any goroutine.
	Lookup func(name string) (Action, bool)
	// Go runs f in a new goroutine that counts as work. nil is a plain
	// go statement.
	Go func(f func())
	// Clock times the waits. nil is the system clock.
	Clock clock.Clock
	// Park tells that the caller waits for a change from outside: a test
	// that waits for no work does not wait for it. unpark undoes it. It
	// is called on the goroutine that ends the wait (a timer, or the
	// loop), before the waiter goes on. nil counts nothing.
	Park func() (unpark func())
	// Watch calls fn on the loop with the state of a source now, if it
	// has one, and with each later state, until stop. It is the watch of
	// a wait: the host refreshes the source once when the watch starts,
	// on the source's natural topics (Topical), and every `every` if it
	// is more than 0, until stop. Watch and stop are safe from any
	// goroutine. nil cannot wait for a source.
	Watch func(ref SourceRef, every time.Duration, fn func(state.State)) (stop func())
}

var _ Exec = (*Executor)(nil)

// Run runs an action. An unknown action gives code 127, as a command
// that is not there.
func (x *Executor) Run(ctx context.Context, ref ActionRef, vars Vars) Result {
	return x.run(ctx, ref, vars, nil, "")
}

// run runs an action at a path, and tells progress (it may be nil)
// about each leaf.
func (x *Executor) run(ctx context.Context, ref ActionRef, vars Vars, progress Progress, path string) Result {
	switch ref.Name {
	case All:
		return x.all(ctx, ref, vars, progress, path)
	case Then:
		return x.then(ctx, ref, vars, progress, path)
	case If:
		return x.cond(ctx, ref, vars, progress, path)
	}
	if progress != nil {
		progress(path, StepRunning, Result{})
		r := x.leaf(WithNote(ctx, func(st StepStatus, detail string) {
			progress(path, st, Result{Notice: detail})
		}), ref, vars)
		progress(path, EndOf(r), r)
		return r
	}
	return x.leaf(ctx, ref, vars)
}

// leaf runs a leaf action or a wait.
func (x *Executor) leaf(ctx context.Context, ref ActionRef, vars Vars) Result {
	if ref.Name == WaitFor {
		return x.wait(ctx, ref.Wait)
	}
	args := vars.Fill(ref.Args)
	var a Action
	ok := false
	if x.Lookup != nil {
		a, ok = x.Lookup(ref.Name)
	}
	if !ok {
		return Result{Name: leafName(ref.Name, args), Code: 127, Stderr: "no action " + ref.Name, Missing: true}
	}
	r := a.Do(ctx, x, args)
	if r.Name == "" {
		r.Name = leafName(ref.Name, args)
	}
	return r
}

func leafName(name string, args []string) string {
	if len(args) == 0 {
		return name
	}
	return name + " " + Show(args)
}

func (x *Executor) goFn(f func()) {
	if x.Go != nil {
		x.Go(f)
		return
	}
	go f()
}

func (x *Executor) clock() clock.Clock {
	if x.Clock == nil {
		return clock.Real()
	}
	return x.Clock
}

func (x *Executor) park() func() {
	if x.Park == nil {
		return func() {}
	}
	return x.Park()
}

// all runs the steps at the same time. A failure does not cancel the
// other steps.
func (x *Executor) all(ctx context.Context, ref ActionRef, vars Vars, progress Progress, path string) Result {
	out := Result{Name: All, Children: make([]Result, len(ref.Steps))}
	if len(ref.Steps) > 0 {
		// The parent only waits for its steps: it is parked, so a step
		// that waits (parked too) lets Settle return. It parks after the
		// steps started, as each step counts as work from its start. The
		// last step to end unparks the parent before that step's own
		// goroutine ends, so its count covers the parent until the parent
		// runs again.
		var mu sync.Mutex
		left := len(ref.Steps)
		var unpark func()
		done := make(chan struct{})
		for i, s := range ref.Steps {
			x.goFn(func() {
				out.Children[i] = x.run(ctx, s, vars, progress, childPath(path, All, i))
				mu.Lock()
				left--
				if left == 0 {
					if unpark != nil {
						unpark()
					}
					close(done)
				}
				mu.Unlock()
			})
		}
		mu.Lock()
		if left > 0 {
			unpark = x.park()
		}
		mu.Unlock()
		<-done
	}
	for _, c := range out.Children {
		if c.Code != 0 {
			out.Code = c.Code
			break
		}
	}
	return out
}

// then runs the steps in order. It stops at the first failure, and at
// the end of ctx.
func (x *Executor) then(ctx context.Context, ref ActionRef, vars Vars, progress Progress, path string) Result {
	out := Result{Name: Then, Children: make([]Result, 0, len(ref.Steps))}
	skip := func(i int, s ActionRef) {
		out.Children = append(out.Children, Result{Name: stepName(s), Skipped: true})
		if progress != nil {
			walkSteps(s, vars, childPath(path, Then, i), func(p string, _ ActionRef) { progress(p, StepSkipped, Result{}) })
		}
	}
	for i, s := range ref.Steps {
		if out.Code != 0 {
			skip(i, s)
			continue
		}
		if ctx.Err() != nil {
			out.Code, out.Stderr = 1, "stopped"
			skip(i, s)
			continue
		}
		r := x.run(ctx, s, vars, progress, childPath(path, Then, i))
		out.Children = append(out.Children, r)
		out.Code = r.Code
	}
	return out
}

// cond runs an If: the test, then the step that it gives. The result
// has the test as its first child, then the steps; the step that does
// not run is Skipped. A test that cannot read its source fails, and
// both steps are skipped.
func (x *Executor) cond(ctx context.Context, ref ActionRef, vars Vars, progress Progress, path string) Result {
	out := Result{Name: If, Children: make([]Result, 1, 1+len(ref.Steps))}
	tp := childPath(path, If, 0)
	if progress != nil {
		progress(tp, StepRunning, Result{})
	}
	t := ref.Test
	s, err := x.waitState(ctx, t.Source, func(state.State) bool { return true }, 0, 0)
	test := Result{Name: t.String(), State: &s}
	if err != nil {
		test = Result{Name: t.String(), Code: 1, Stderr: err.Error()}
	}
	out.Children[0] = test
	if progress != nil {
		st := StepDone
		if test.Failed() {
			st = StepFailed
		}
		progress(tp, st, test)
	}
	run := -1
	if !test.Failed() {
		run = 1
		if t.Holds(s) {
			run = 0
		}
	}
	out.Code = test.Code
	for i, step := range ref.Steps {
		p := childPath(path, If, i+1)
		if i != run {
			out.Children = append(out.Children, Result{Name: stepName(step), Skipped: true})
			if progress != nil {
				walkSteps(step, vars, p, func(q string, _ ActionRef) { progress(q, StepSkipped, Result{}) })
			}
			continue
		}
		r := x.run(ctx, step, vars, progress, p)
		out.Children = append(out.Children, r)
		out.Code = r.Code
	}
	return out
}

// stepName gives the name of a step that did not run.
func stepName(ref ActionRef) string {
	switch ref.Name {
	case All, Then, If:
		return ref.Name
	case WaitFor:
		return waitName(ref.Wait)
	}
	return leafName(ref.Name, ref.Args)
}

func waitName(w Wait) string {
	if w.Source.Name == "" {
		return "wait " + w.Delay.String()
	}
	return "wait " + w.Source.String() + " " + w.State
}

// wait waits for a state or a delay. With a timeout, the end of the
// time fails it.
func (x *Executor) wait(ctx context.Context, w Wait) Result {
	name := waitName(w)
	if w.Source.Name == "" {
		if !x.sleep(ctx, w.Delay) {
			return Result{Name: name, Code: 1, Stderr: "stopped"}
		}
		return Result{Name: name}
	}
	// A wait on a source checks: it shows each state that it sees.
	Checking(ctx, "")
	s, err := x.waitState(ctx, w.Source, func(s state.State) bool {
		if s.Name == w.State {
			return true
		}
		Checking(ctx, s.Name)
		return false
	}, w.Timeout, w.Every)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, errTimedOut) && w.Reason != "" {
			msg = w.Reason
		}
		return Result{Name: name, Code: 1, Stderr: msg}
	}
	return Result{Name: name, State: &s}
}

// sleep waits for d, parked. It is false when ctx ended.
func (x *Executor) sleep(ctx context.Context, d time.Duration) bool {
	return SleepParked(ctx, x.clock(), x.park, d)
}

// SleepParked waits for d on clk, parked (see Executor.Park): a test
// that settles does not wait for it, and moves the clock. It is false
// when ctx ended first.
func SleepParked(ctx context.Context, clk clock.Clock, park func() (unpark func()), d time.Duration) bool {
	// The timer starts before the park: a Settle returns at the park, and
	// a timer set after it can start after the test moved the clock.
	var mu sync.Mutex
	ended := false
	var unpark func()
	end := func() bool {
		mu.Lock()
		defer mu.Unlock()
		if ended {
			return false
		}
		ended = true
		if unpark != nil {
			unpark()
		}
		return true
	}
	done := make(chan struct{})
	t := clk.AfterFunc(d, func() {
		if end() {
			close(done)
		}
	})
	mu.Lock()
	if !ended {
		unpark = park()
	}
	mu.Unlock()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		t.Stop()
		end()
		return false
	}
}

// Wait waits for a state of a source, with no timeout.
func (x *Executor) Wait(ctx context.Context, ref SourceRef, until func(state.State) bool) (state.State, error) {
	return x.waitState(ctx, ref, until, 0, 0)
}

// ErrNoWatch is the error of a wait for a source with no Watch.
var ErrNoWatch = errors.New("cannot wait for a source here")

func (x *Executor) waitState(ctx context.Context, ref SourceRef, until func(state.State) bool, timeout, every time.Duration) (state.State, error) {
	if x.Watch == nil {
		return state.State{}, ErrNoWatch
	}
	type end struct {
		s   state.State
		err error
	}
	ch := make(chan end, 1)
	var mu sync.Mutex
	finished := false
	var unpark func()
	finish := func(e end) {
		mu.Lock()
		defer mu.Unlock()
		if finished {
			return
		}
		finished = true
		// Unpark before the waiter goes on, on the goroutine that ends
		// the wait, so a Settle after it waits for the waiter.
		if unpark != nil {
			unpark()
		}
		ch <- e
	}
	stop := x.Watch(ref, every, func(s state.State) {
		if until(s) {
			finish(end{s: s})
		}
	})
	defer stop()
	if timeout > 0 {
		t := x.clock().AfterFunc(timeout, func() {
			finish(end{err: fmt.Errorf("%w after %s waiting for %s", errTimedOut, seconds(timeout), ref.String())})
		})
		defer t.Stop()
	}
	// Park only after the watch is asked for and the timeout is set: the
	// post of the watch counts as work, and a Settle returns at the park.
	// A timer set after the park can start after the test moved the
	// clock, and then it ends too late.
	mu.Lock()
	if !finished {
		unpark = x.park()
	}
	mu.Unlock()
	select {
	case e := <-ch:
		return e.s, e.err
	case <-ctx.Done():
		finish(end{err: ctx.Err()})
		e := <-ch
		return e.s, e.err
	}
}

// errTimedOut is the error of a wait whose time ran out.
var errTimedOut = errors.New("timed out")

func seconds(d time.Duration) string {
	s := strconv.FormatFloat(d.Seconds(), 'f', -1, 64)
	return s + " s"
}

// Failure is one failed leaf of a result tree, and its path: "all[2]"
// or "then[0].all[1]". A leaf at the top has the path "".
type Failure struct {
	Path   string
	Result Result
}

// Failures gives the failed leaves of a result, in order. A skipped
// step is not a failure.
func Failures(r Result) []Failure {
	var out []Failure
	var walk func(path string, r Result)
	walk = func(path string, r Result) {
		if r.Skipped || r.Code == 0 {
			return
		}
		if len(r.Children) == 0 {
			out = append(out, Failure{Path: path, Result: r})
			return
		}
		for i, c := range r.Children {
			p := r.Name + "[" + strconv.Itoa(i) + "]"
			if path != "" {
				p = path + "." + p
			}
			walk(p, c)
		}
	}
	walk("", r)
	return out
}

// Join gives the path and the leaf name as one text for the log.
func (f Failure) Join() string {
	return strings.TrimSpace(f.Path + " " + f.Result.Name)
}
