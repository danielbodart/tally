// Command avdeck shows the library level of tally: a main.go that
// composes tally in Go with its own list of modules. It is the start of
// the AV deck on the Raspberry Pi (docs/av-control.md). The tally
// binary is the same thing with every standard module: see
// internal/app.
//
// Run it as the tally binary runs:
//
//	go run ./examples/avdeck check --config examples/avdeck/layout.json
//	go run ./examples/avdeck --config examples/avdeck/layout.json
//
// The layout is JSON, as for the tally binary. Only the modules of this
// list can mount.
//
// The wiring (cli, module, surface) and the modules are still in
// internal/, so only code in this repository can use them. The drivers
// and the look are public: driver/streamdeck drives the deck, and
// look/render, look/render/raster and look/jpeg444 draw a key. The
// denon and cec modules use the public drivers driver/denon and
// driver/cec; the ir module will use a public driver below driver/ too.
package main

import (
	"os"

	"github.com/danielbodart/tally/internal/cli"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/surface"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "development"

func main() {
	os.Exit(cli.Main(version, wiring, os.Args[1:], os.Stdout, os.Stderr))
}

// wiring gives the modules of the AV deck, in the order of the wiring.
// The Pi has no desktop: no session bus, no sound server and no
// headset. So the media, display, audio and headset modules are not in
// the list, and the deck never connects to a session bus.
func wiring(func(string)) cli.System {
	return cli.System{
		Modules: []module.Module{
			// Commands are the escape hatch until the modules below
			// exist.
			command.New(command.Options{}),
			// The input, power, volume, mute and sound mode of the Denon
			// AVR-X2300W over telnet.
			denon.New(denon.Options{Dial: denon.Net}),
			// The power of each device by its HDMI path, the active
			// source, standby and the remote keys, over /dev/cec*. The
			// deck's sleep can follow the power of the projector.
			cec.New(cec.Kernel()),
			// The one IR queue of the room and its code library, over
			// /dev/lirc0: the Sky puck's power and keys.
			ir.New(ir.LIRC()),
			// The trackpad, the keyboard and the gamepad of a remote. They
			// open only with --virtual-inputs.
			hid.New(hid.Options{}),
		},
		Decks:         surface.HID{},
		VirtualInputs: hid.New(hid.Uinput()),
	}
}
