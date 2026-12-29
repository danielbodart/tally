// Package provider holds the interfaces between tally and the system it
// runs on that have no module yet: the media player of the headset, the
// ATEM, the headset and the camera. The
// implementations are in the packages below this one, and only package
// platform knows which ones a system gets. The commands are the command
// module (internal/modules/command).
// This package has no implementation.
package provider

import "context"

// Player controls the last active media player, as playerctld follows
// it.
//
// TODO(step 8): the headset module uses the media module's actions, and
// this goes.
type Player interface {
	// Active gives the bus name of the active player and its
	// PlaybackStatus: "Playing", "Paused" or "Stopped". ok is false when
	// there is no player.
	Active(ctx context.Context) (bus, status string, ok bool, err error)
	// Pause pauses the player with this bus name.
	Pause(ctx context.Context, bus string) error
	// Play plays the player with this bus name.
	Play(ctx context.Context, bus string) error
}

// FadeState is the state of an ATEM's fade to black.
type FadeState string

const (
	FadeOffline    FadeState = "offline"
	FadeLive       FadeState = "live"
	FadeBlack      FadeState = "black"
	FadeTransition FadeState = "transition"
)

// FadeStatus is the fade to black of an ATEM, with the progress of a
// fade that runs.
type FadeStatus struct {
	State FadeState
	// Remaining is the number of frames left of a fade that runs. Rate is
	// the length of a fade in frames, or 0 when not known.
	Remaining, Rate int
}

// Progress tells how far a fade that runs is, from 0 to 1. ok is false
// when no fade runs, or the rate is not known.
func (s FadeStatus) Progress() (p float64, ok bool) {
	if s.State != FadeTransition || s.Rate <= 0 {
		return 0, false
	}
	p = 1 - float64(s.Remaining)/float64(s.Rate)
	return max(0, min(1, p)), true
}

// Fade is the fade to black of one ATEM switcher. It connects and
// connects again by itself.
type Fade interface {
	// States sends each change of the status: of the state, and of the
	// frames of a fade that runs. The first value is FadeOffline. Values
	// that the reader did not take yet merge into the newest.
	States() <-chan FadeStatus
	// Toggle starts an auto fade on mix effect 1. Offline, it fails with
	// "atem <host> is offline".
	Toggle(ctx context.Context) error
	// Close disconnects. States closes.
	Close() error
}

// MicSwitch is the state of the mute switch of a headset's mic.
type MicSwitch int

const (
	// MicUnknown: the headset did not tell, or it is off.
	MicUnknown MicSwitch = iota
	// MicLive: the switch is open; the mic sends sound.
	MicLive
	// MicMuted: the switch mutes the mic.
	MicMuted
)

// Charge tells how a headset gets its power.
type Charge int

const (
	ChargeUnknown Charge = iota
	// ChargeCharging: on a cable, and the battery charges.
	ChargeCharging
	// ChargePlugged: on a cable, and the battery does not charge (full).
	ChargePlugged
	// ChargeBattery: on its battery.
	ChargeBattery
)

// HeadsetState is the state of a wireless headset and of its USB dongle.
// The zero value is no dongle.
type HeadsetState struct {
	// Present tells that the dongle is there and tally can read it.
	Present bool
	// Connected tells that the headset is on and linked to the dongle.
	Connected bool
	// Battery is the charge in percent, 0..100, or -1 when not known.
	Battery int
	Charge  Charge
	Mic     MicSwitch
	// Bluetooth tells that the headset plays its Bluetooth link, not the
	// dongle. The mic of the dongle then does not send sound.
	Bluetooth bool
	// ModeKnown tells that the headset told its audio mode (dongle or
	// Bluetooth) since it connected. Until then, Bluetooth is false but
	// not known.
	ModeKnown bool
	// Mix is the last position of the ChatMix wheel, from an event of
	// the wheel in ChatMix mode. It is not known until such an event.
	Mix ChatMix
}

// ChatMix is a position of a headset's ChatMix wheel: the level of the
// game (the music) and of the chat, in percent. One axis: in the middle
// both are 100; toward one end the chat goes down to 0, toward the other
// end the game goes down to 0.
type ChatMix struct {
	// Known tells that the wheel sent a position.
	Known      bool
	Game, Chat int
}

// HeadsetOptions are what Changes asks of the headset.
type HeadsetOptions struct {
	// ChatMix turns the software ChatMix of the dongle on, so that the
	// wheel can send its position. It is not saved in the headset.
	ChatMix bool
}

// Headset follows a wireless headset through its dongle.
type Headset interface {
	// Changes sends the state at each change, and first the state at the
	// start. When the dongle goes, it sends a state with Present false,
	// and it opens the dongle again when it comes back. Values that the
	// reader did not take yet merge into the newest. The channel closes
	// when ctx ends.
	Changes(ctx context.Context, opts HeadsetOptions) <-chan HeadsetState
}

// CameraUse tells if a program uses a camera.
type CameraUse struct {
	// On tells that a program uses the camera: over PipeWire, or with
	// the V4L2 device open.
	On bool
	// App is the name of the program, or "" when it has none.
	App string
}

// Cameras follows the programs that use a camera.
type Cameras interface {
	// Changes sends the use of the camera whose V4L2 name holds device,
	// at each change, and first the use at the start. While the camera
	// is not there, the use is the zero CameraUse. Values that the
	// reader did not take yet merge into the newest. The channel closes
	// when ctx ends.
	Changes(ctx context.Context, device string) <-chan CameraUse
}
