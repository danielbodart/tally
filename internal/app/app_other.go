//go:build !linux

package app

import (
	"github.com/danielbodart/tally/internal/cli"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/display"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/surface"
)

// New gives the wiring of the other systems. Commands, the ATEM and the
// Denon receivers work everywhere: they need only the network. CEC
// needs the Linux kernel CEC API, so its sources are "none" here. The
// other modules have no driver here yet, so their sources stay "none"
// and their actions fail, with no log: a config for
// Linux still checks. The IR emitters stay "absent": only Linux has
// LIRC. The decks need a transport of the system; on
// Windows that is the next step (docs/building-blocks.md, "Windows").
func New(log func(string)) cli.System { return With(log, Standard()) }

// Standard gives the play-room drivers of the other systems: Denon
// over telnet, and no CEC and no IR.
func Standard() Drivers {
	return Drivers{Denon: denon.Options{Dial: denon.Net}, CEC: cec.Kernel(), IR: ir.Options{}}
}

// With gives the wiring of the other systems with the play-room
// drivers of d.
func With(_ func(string), d Drivers) cli.System {
	return cli.System{
		Modules: []module.Module{
			command.New(command.Options{}),
			atem.New(atem.Options{Dial: atem.Net}),
			denon.New(d.Denon),
			camera.New(camera.Options{}),
			audio.New(audio.Options{}),
			headset.New(headset.Options{}),
			media.New(media.Options{}),
			display.New(display.Options{}),
			cec.New(d.CEC),
			ir.New(d.IR),
			hid.New(d.HID),
		},
		Decks: surface.HID{},
	}
}
