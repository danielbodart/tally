//go:build harmony

package main

import _ "embed"

// The program for a Harmony remote, for its updates (docs/harmony-remote.md,
// "Updates over the link"). Only ./run release sets the tag, right after it
// builds the program. So a tally of `go build` needs no Zig, and never
// brings an old file.
//
//go:embed remote/zig-out/bin/tally-remote
var harmony []byte

func init() { remoteProgram = harmony }
