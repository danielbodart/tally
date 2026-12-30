// tally: a Stream Deck + daemon, configured from one JSON file.
//
// This is the config level: one binary with every standard module of
// its system (internal/app). The JSON config chooses which modules
// mount. For the library level, see examples/avdeck.
package main

import (
	"os"

	"github.com/danielbodart/tally/internal/app"
	"github.com/danielbodart/tally/internal/app/sim"
	"github.com/danielbodart/tally/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "development"

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "sim" {
		// The simulator of the play room: docs/simulator.md.
		os.Exit(sim.Main(version, args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(cli.Main(version, app.New, args, os.Stdout, os.Stderr))
}
