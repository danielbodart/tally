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

// New gives the wiring of Linux: commands with os/exec, the ATEM over
// UDP, Denon receivers over telnet, the use of a camera over PipeWire
// and /proc, the sound server over the PulseAudio protocol, the
// SteelSeries Arctis headset over hidraw, the media players over MPRIS
// on the session bus, the GNOME display over Mutter's DisplayConfig,
// HDMI-CEC over the kernel CEC API (/dev/cec*), the IR emitters over
// LIRC (/dev/lirc*), and the decks over hidraw. It does no I/O: each
// driver opens when its module mounts.
func New(log func(string)) cli.System { return With(log, Standard()) }

// Standard gives the play-room drivers of Linux: Denon over telnet,
// CEC over /dev/cec*, IR over /dev/lirc*.
func Standard() Drivers {
	return Drivers{Denon: denon.Options{Dial: denon.Net}, CEC: cec.Kernel(), IR: ir.LIRC()}
}

// With gives the wiring of Linux with the play-room drivers of d.
func With(log func(string), d Drivers) cli.System {
	players, closeBus := media.Linux(log)
	return cli.System{
		Modules: []module.Module{
			command.New(command.Options{}),
			atem.New(atem.Options{Dial: atem.Net}),
			denon.New(d.Denon),
			camera.New(camera.Linux(log)),
			audio.New(audio.Linux(log)),
			headset.New(headset.Linux(log)),
			media.New(players),
			display.New(display.Linux(log)),
			cec.New(d.CEC),
			ir.New(d.IR),
			hid.New(d.HID),
		},
		Decks:         surface.HID{},
		VirtualInputs: hid.New(hid.Uinput()),
		Close:         closeBus,
	}
}
