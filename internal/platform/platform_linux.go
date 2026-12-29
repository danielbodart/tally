// Package platform builds the providers of this system. It is the only
// package that knows the concrete providers; each system has one file.
package platform

import (
	"github.com/danielbodart/tally/internal/driver/mpris"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/display"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/provider/arctis"
	"github.com/danielbodart/tally/internal/surface"
)

// Set is the providers of one system.
//
// TODO(step 8): Headset and Player move into the headset module. The
// commands are the command module, and the sound server, the media, the
// display, the ATEM and the camera drivers the Options of their modules.
type Set struct {
	// Audio is the driver of the audio module.
	Audio audio.Options
	// Media are the drivers of the media module.
	Media media.Options
	// Player pauses and plays the active player, for the headset's
	// pauseMedia. It can be nil.
	Player provider.Player
	// Atem and Camera are the drivers of the atem and camera modules.
	Atem   atem.Options
	Camera camera.Options
	Decks  surface.Opener
	// Display is the driver of the display module.
	Display display.Options
	// Headset follows the headset's dongle. It can be nil.
	Headset provider.Headset
	// Close ends the connections that the providers keep. Call it once,
	// at the end. It can be nil.
	Close func()
}

// New gives the providers of Linux: the sound server over the
// PulseAudio protocol, the media players over MPRIS on the session bus,
// the ATEM over UDP, the decks over hidraw, the GNOME display over
// Mutter's DisplayConfig on the session bus, the SteelSeries Arctis
// headset over hidraw, and the use of a camera over PipeWire and /proc.
func New(log func(string)) Set {
	player := &mpris.Media{Log: log}
	return Set{
		Audio:   audio.Linux(log),
		Media:   media.Linux(player),
		Player:  player,
		Atem:    atem.Options{Dial: atem.Net},
		Camera:  camera.Linux(log),
		Decks:   surface.HID{},
		Display: display.Linux(log),
		Headset: &arctis.Headset{Log: log},
		Close:   func() { _ = player.Close() },
	}
}
