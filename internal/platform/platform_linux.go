// Package platform builds the providers of this system. It is the only
// package that knows the concrete providers; each system has one file.
package platform

import (
	"github.com/danielbodart/tally/internal/driver/mpris"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/provider/arctis"
	provatem "github.com/danielbodart/tally/internal/provider/atem"
	"github.com/danielbodart/tally/internal/provider/camera"
	"github.com/danielbodart/tally/internal/provider/pulse"
	"github.com/danielbodart/tally/internal/provider/screen"
	"github.com/danielbodart/tally/internal/surface"
)

// Set is the providers of one system.
//
// TODO(step 5 to step 8): each field moves into its module: Audio,
// Recorders, Sources and Mute into audio (step 5), Display into display
// (step 6), Fade and Cameras into atem and camera (step 7), Headset and
// Player into headset (step 8). The commands are the command module, the
// media drivers the media module's Options.
type Set struct {
	Audio provider.AudioEvents
	// Media are the drivers of the media module.
	Media media.Options
	// Player pauses and plays the active player, for the headset's
	// pauseMedia. It can be nil.
	Player provider.Player
	Fade   func(host string) provider.Fade
	Decks  surface.Opener
	// Display tells when the monitors go off. It can be nil.
	Display provider.Display
	// Headset follows the headset's dongle. It can be nil.
	Headset provider.Headset
	// Mute sets the mute of the default input. It can be nil.
	Mute provider.SourceMute
	// Recorders tells when a program records. It can be nil.
	Recorders provider.Recorders
	// Sources tells which inputs the sound server has. It can be nil.
	Sources provider.Sources
	// Cameras tells when a program uses a camera. It can be nil.
	Cameras provider.Cameras
	// Close ends the connections that the providers keep. Call it once,
	// at the end. It can be nil.
	Close func()
}

// New gives the providers of Linux: the events of
// the sound server over the PulseAudio protocol, the media players over
// MPRIS on the session bus, the ATEM over UDP, the decks over hidraw, and
// the GNOME display over Mutter's DisplayConfig on the session bus, the
// SteelSeries Arctis headset over hidraw, and the mute of the default
// input, the programs that record and the inputs over the PulseAudio
// protocol, and the use of a camera over PipeWire and /proc.
func New(log func(string)) Set {
	player := &mpris.Media{Log: log}
	return Set{
		Audio:     pulse.Events{Log: log},
		Media:     media.Linux(player),
		Player:    player,
		Fade:      func(host string) provider.Fade { return provatem.New(host, log) },
		Decks:     surface.HID{},
		Display:   &screen.Display{Log: log},
		Headset:   &arctis.Headset{Log: log},
		Mute:      pulse.Mute{},
		Recorders: pulse.Recorders{Log: log},
		Sources:   pulse.Sources{Log: log},
		Cameras:   &camera.Cameras{Log: log},
		Close:     func() { _ = player.Close() },
	}
}
