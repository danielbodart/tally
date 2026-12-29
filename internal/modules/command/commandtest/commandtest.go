// Package commandtest holds the fake of the command module's runner,
// for the tests of the wiring. It writes to a testkit.Tape.
package commandtest

import (
	"sync"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/testkit"
)

// Runner is a fake command runner. It answers a command by its argv as
// core.Show gives it. An unknown command gives code 127 and "not
// found", as a command that cannot start.
type Runner struct {
	mu      sync.Mutex
	answers map[string]command.Output
	tape    *testkit.Tape
}

// NewRunner gives a Runner that writes "run <argv>" to tape.
func NewRunner(tape *testkit.Tape) *Runner {
	return &Runner{answers: map[string]command.Output{}, tape: tape}
}

// Answer sets the result of a command, as core.Show gives it.
func (r *Runner) Answer(cmd string, res command.Output) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[cmd] = res
}

// Output runs a command, for the command module.
func (r *Runner) Output(argv []string) command.Output {
	cmd := core.Show(argv)
	r.tape.Write("run " + cmd)
	r.mu.Lock()
	defer r.mu.Unlock()
	res, ok := r.answers[cmd]
	if !ok {
		return command.Output{Code: 127, Stderr: "not found"}
	}
	return res
}
