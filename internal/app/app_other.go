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
func New(func(string)) cli.System {
	return cli.System{
		Modules: []module.Module{
			command.New(command.Options{}),
			atem.New(atem.Options{Dial: atem.Net}),
			denon.New(denon.Options{Dial: denon.Net}),
			camera.New(camera.Options{}),
			audio.New(audio.Options{}),
			headset.New(headset.Options{}),
			media.New(media.Options{}),
			display.New(display.Options{}),
			cec.New(cec.Kernel()),
			ir.New(ir.Options{}),
		},
		Decks: surface.HID{},
	}
}
