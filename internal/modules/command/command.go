// Package command is the command module. It gives:
//
//   - the action "exec": run a command and wait for its end. An argv in
//     the config is this action.
//   - the source "exec": a status from the output of a command. It runs
//     at the open and at each refresh; refreshes while it runs give one
//     more run, not many. Parse reads the output.
//   - the source "follow": a long-lived command. Each chunk of its
//     output with a whole line emits, 50 ms after the last one of a
//     burst. It emits once at each (re)start, too. A status with a
//     follow trigger runs again at each emit.
//
// Commands have no timeout and are not killed at the stop. A command
// that cannot start gives code 127; a signal gives 128 + the signal.
package command

import (
	"context"
	"strings"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// Name is the name of the module.
const Name = "command"

// The names of the sources. The action is core.ExecAction.
const (
	ExecSource   = core.ExecSource
	FollowSource = core.FollowSource
)

// Options are the parts of the system that the module uses. Tests
// replace them.
type Options struct {
	// Run runs a command and waits for its end. nil is Run, with
	// os/exec.
	Run func(argv []string) Output
	// Lines runs a long-lived command until ctx ends. The channel gets a
	// value at each start and for each chunk of output with a whole
	// line. nil is a Follower, with os/exec, on the host's log and clock.
	Lines func(ctx context.Context, argv []string) <-chan struct{}
}

// New gives the command module.
func New(o Options) module.Module { return mod{o: o} }

type mod struct{ o Options }

func (mod) Name() string            { return Name }
func (mod) Section() module.Section { return module.Section{} }

func (mod) Provides() module.Provides {
	return module.Provides{Sources: []string{ExecSource, FollowSource}, Actions: []string{core.ExecAction}}
}

// Parse reads the output of a command as a state, by the one rule of
// tally:
//
//   - Line 1 is the name of the state, trimmed.
//   - Each later line "key=value" is a field. It splits at the first
//     "=", and both parts are trimmed. Other lines do nothing.
//   - When line 1 has a "=", there is no name line: line 1 is a field
//     too, and the field "state" gives the name.
//
// Empty output gives the default state. So does a failed command: see
// the exec source.
func Parse(stdout string) state.State {
	lines := strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n")
	first := strings.TrimSpace(lines[0])
	var s state.State
	fields := lines[1:]
	named := !strings.Contains(first, "=")
	if named {
		s.Name = first
	} else {
		fields = lines
	}
	for _, l := range fields {
		k, v, ok := strings.Cut(l, "=")
		if k = strings.TrimSpace(k); !ok || k == "" {
			continue
		}
		if s.Values == nil {
			s.Values = map[string]string{}
		}
		s.Values[k] = strings.TrimSpace(v)
	}
	if !named {
		s.Name = s.Values["state"]
	}
	return s
}

// run gives the Run of the options, else Run.
func (m mod) run() func([]string) Output {
	if m.o.Run != nil {
		return m.o.Run
	}
	return Run
}

// Read runs a status command once, for `tally render --live`. A failed
// command gives the default state.
func (m mod) Read(_ context.Context, _ any, ref core.SourceRef) (state.State, bool) {
	if ref.Name != ExecSource {
		return state.State{}, false
	}
	out := m.run()(ref.Args)
	if out.Code != 0 {
		return state.State{}, true
	}
	return Parse(out.Stdout), true
}

func (m mod) Mount(h module.Host, _ any) func() {
	run := m.run()
	lines := m.o.Lines
	if lines == nil {
		lines = Follower{Log: h.Log, Clock: h.Clock()}.Lines
	}
	h.Action(core.ExecAction, execAction{run: run})
	h.Source(ExecSource, statusSource{h: h, run: run})
	h.Source(FollowSource, followSource{h: h, lines: lines})
	return nil
}

// execAction runs a command. Its result has the parsed output as its
// state: a dial takes it when its panel can read it, also after a
// failure.
type execAction struct {
	run func([]string) Output
}

func (a execAction) Do(_ context.Context, _ core.Exec, args []string) core.Result {
	out := a.run(args)
	s := Parse(out.Stdout)
	return core.Result{Name: core.Show(args), Code: out.Code, Stderr: out.Stderr, State: &s}
}

// statusSource is a status from a command's output. A failed command
// gives the default state; its Report tells the failure apart.
type statusSource struct {
	h   module.Host
	run func([]string) Output
}

func (s statusSource) Open(env core.Env, emit func(state.State)) core.Handle {
	argv := env.Args
	run, h := s.run, s.h
	st := &statusHandle{}
	st.serial = core.NewSerial(func(done func()) {
		h.Spawn(func(context.Context) func() {
			out := run(argv)
			return func() {
				if env.Report != nil {
					env.Report(core.Result{Name: core.Show(argv), Code: out.Code, Stderr: out.Stderr})
				}
				s := state.State{}
				if out.Code == 0 {
					s = Parse(out.Stdout)
				}
				emit(s)
				// The emit posts; done comes after it.
				h.Post(done)
			}
		})
	})
	st.serial.Run(nil)
	return st
}

type statusHandle struct{ serial *core.Serial }

func (s *statusHandle) Refresh(done func()) { s.serial.Run(done) }

// Close does nothing: a command that runs is not killed, and the engine
// drops its result after the stop.
func (s *statusHandle) Close() {}

// followSource runs a long-lived command, and emits when it prints a
// line.
type followSource struct {
	h     module.Host
	lines func(context.Context, []string) <-chan struct{}
}

func (f followSource) Open(env core.Env, emit func(state.State)) core.Handle {
	ctx, cancel := context.WithCancel(env.Ctx)
	d := core.NewDebounce(f.h.Clock(), core.TopicDebounce, func() { emit(state.State{Name: "line"}) })
	ch := f.lines(ctx, env.Args)
	// The reader is the source's own goroutine: it does not count as
	// work, only its emits do.
	go func() {
		for range ch {
			d.Call()
		}
	}()
	return &followHandle{cancel: cancel, d: d}
}

type followHandle struct {
	cancel context.CancelFunc
	d      *core.Debounce
}

// Refresh does nothing: the command tells of its changes by itself.
func (f *followHandle) Refresh(done func()) {
	if done != nil {
		done()
	}
}

// Close ends the command (SIGTERM) and the debounce.
func (f *followHandle) Close() {
	f.cancel()
	f.d.Stop()
}
