// Package app is the wiring of the tally binary: the config level. It
// gives every standard module of a system, in the order of the wiring,
// with the drivers of that system. Each system has one file. The config
// chooses which modules mount; the others sleep.
//
// The order of the wiring is the order of the overlays of a slot (see
// module.Overlay). The camera overlay gives a whole face while a key is
// held, so it comes before the overlays of the audio module, which go
// on top of it. The headset faces of the mic key win over NO MIC and the
// program that records, so the headset comes after the audio module.
//
// To remove a module, delete its package and its line in each file of
// this package. To compose tally in Go with other modules, copy a file
// of this package into your own main.go: see examples/avdeck.
package app

import (
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/modules/ir"
)

// Drivers are the drivers of the play-room modules. Standard gives the
// real ones of the system. The simulator of the room (package sim)
// gives its own, so tally runs with no Denon, CEC bus or IR unit.
type Drivers struct {
	Denon denon.Options
	CEC   cec.Options
	IR    ir.Options
	// HID is the mouse, keyboard and gamepad that the apps of a remote use.
	// Standard gives none.
	HID hid.Options
}
