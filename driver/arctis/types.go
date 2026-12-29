package arctis

// MicSwitch is the state of the mute switch of the headset's mic.
type MicSwitch int

const (
	// MicUnknown: the headset did not tell, or it is off.
	MicUnknown MicSwitch = iota
	// MicLive: the switch is open; the mic sends sound.
	MicLive
	// MicMuted: the switch mutes the mic.
	MicMuted
)

// Charge tells how the headset gets its power.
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

// State is the state of the headset and of its USB dongle. The zero
// value is no dongle.
type State struct {
	// Present tells that the dongle is there and the package can read
	// it.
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

// ChatMix is a position of the ChatMix wheel: the level of the game (the
// music) and of the chat, in percent. One axis: in the middle both are
// 100; toward one end the chat goes down to 0, toward the other end the
// game goes down to 0.
type ChatMix struct {
	// Known tells that the wheel sent a position.
	Known      bool
	Game, Chat int
}

// Options are what Changes asks of the headset.
type Options struct {
	// ChatMix turns the software ChatMix of the dongle on, so that the
	// wheel can send its position. It is not saved in the headset.
	ChatMix bool
}
