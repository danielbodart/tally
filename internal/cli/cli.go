// Package cli is tally's command line: the daemon, check, render and
// calibrate, with the usage text and exit codes of the TypeScript tally
// (src/main.ts).
package cli

import "io"

// Main runs tally with the arguments (without the program name) and
// gives the exit code: 0 success, 1 an error, 2 a usage error.
func Main(version string, args []string, stdout, stderr io.Writer) int {
	panic("cli.Main: not implemented yet (unit U6)")
}
