package ir

import "github.com/danielbodart/tally/internal/module"

// OnWait sets a function that runs each time a send starts to wait in
// the IR queue of m, from the next mount.
func OnWait(m module.Module, f func()) { m.(*mod).onWait = f }
