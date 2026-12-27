// Package command runs the config's commands with os/exec: the Runner
// and the Follower of package provider. It works on any system.
package command

import (
	"context"

	"github.com/danielbodart/tally/internal/provider"
)

// Runner runs commands with the daemon's environment.
type Runner struct{}

// Run runs argv and waits for it to end. It has no timeout.
func (Runner) Run(argv []string) provider.Result {
	panic("command.Run: not implemented yet (unit U5)")
}

// Follower runs long-lived commands, and starts them again when they end.
type Follower struct {
	// Log writes one line to the log, as "<command> ended (exit 1); starting it again".
	Log func(string)
}

// Lines runs argv until ctx ends.
func (f Follower) Lines(ctx context.Context, argv []string) <-chan struct{} {
	panic("command.Lines: not implemented yet (unit U5)")
}

var (
	_ provider.Runner   = Runner{}
	_ provider.Follower = Follower{}
)
