// tally: a Stream Deck + daemon, configured from one JSON file.
//
// This is the config level: one binary with every standard module of
// its system (internal/app). The JSON config chooses which modules
// mount. For the library level, see examples/avdeck.
package main

import (
	"os"

	"github.com/danielbodart/tally/internal/app"
	"github.com/danielbodart/tally/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "development"

func main() {
	os.Exit(cli.Main(version, app.New, os.Args[1:], os.Stdout, os.Stderr))
}
