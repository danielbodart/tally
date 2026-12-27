// Package atem is the Fade of package provider over the ATEM client in
// internal/atem: the fade to black state of mix effect 1, and its toggle.
// It logs "atem <host>: connected" and "atem <host>: disconnected".
package atem

import "github.com/danielbodart/tally/internal/provider"

// New connects to the switcher at host.
func New(host string, log func(string)) provider.Fade {
	panic("provider/atem.New: not implemented yet (unit U5)")
}
