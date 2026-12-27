// tally: a Stream Deck + daemon, configured from one JSON file.
package main

import (
	"os"

	"github.com/danielbodart/tally/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "development"

func main() {
	os.Exit(cli.Main(version, os.Args[1:], os.Stdout, os.Stderr))
}
