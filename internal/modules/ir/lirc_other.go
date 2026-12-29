//go:build !linux

package ir

// LIRC gives no driver: only Linux has LIRC devices. Each emitter stays
// absent, and `tally ir learn` fails.
func LIRC() Options { return Options{} }
