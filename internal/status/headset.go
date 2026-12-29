package status

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

// The faces of the keys that use the headset. See the "headset" object
// in the README.

// HeadsetActive tells if the status output of the output key picks a
// state other than "default": the headset is then the active setup.
func HeadsetActive(k *config.CommandKey, stdout string) bool {
	s := face.SelectState(k.States, stdout)
	return s != "" && s != "default"
}

// HeadsetFace is the face of the output key. Without the dongle, it is
// the face of the status. With the headset off, it is dim with the word
// OFF. In Bluetooth mode, it is blue with the word BLUETOOTH and the
// Bluetooth rune: blue and dark text when the setup is active, dark blue
// when not. Else it is the face of the status with the battery: a badge
// in the corner, and the percent after the state word.
func HeadsetFace(k *config.CommandKey, stdout string, hs provider.HeadsetState) view.Face {
	f := face.Select(k.Face, k.States, stdout)
	switch {
	case !hs.Present:
	case !hs.Connected:
		f.Tone, f.Icon, f.Sub, f.Blink = "dim", config.BuiltinIcon("headset-off"), "Off", false
	case hs.Bluetooth:
		f.Tone, f.Sub, f.Badge, f.Blink = "bluetooth-idle", "Bluetooth", view.BadgeBluetooth, false
		if HeadsetActive(k, stdout) {
			f.Tone = "bluetooth"
		}
		// The icon of the key, not the icon of a state such as a muted
		// output: the output of the dongle does not play.
		if k.Face.Icon != nil {
			f.Icon = k.Face.Icon
		}
	case hs.Battery >= 0:
		f.Badge = view.BadgeBattery
		f.Battery = BatteryOf(hs, k.Headset)
	}
	return f
}

// BatteryOf gives the battery of a headset, with the levels of the
// "headset" object.
func BatteryOf(hs provider.HeadsetState, h config.Headset) view.Battery {
	b := view.Battery{Percent: max(0, min(100, hs.Battery)), Charging: hs.Charge == provider.ChargeCharging}
	switch {
	case b.Percent <= h.BatteryCritical:
		b.Level = view.BatteryCritical
	case b.Percent <= h.BatteryLow:
		b.Level = view.BatteryLow
	}
	return b
}

// MicFace is the face of the mic key. While the headset is the active
// setup (active) and the dongle is there: with the headset off, it is dim
// with the word NO MIC; in Bluetooth mode, it is blue with the word
// BLUETOOTH and the Bluetooth rune, as the mic of the dongle then sends
// no sound; with the switch on the headset muted, it is red with the word
// HEADSET and a headset badge. Else, while the input that "needs" names
// is not there (missing), it is NoMic. Else, and with flash off, it is
// the CommandFace. With flash on, it is PRESS ON HEADSET: a press on the
// deck cannot unmute the switch.
func MicFace(k *config.CommandKey, stdout string, hs provider.HeadsetState, active, flash, missing bool, rec provider.Recording) view.Face {
	if flash {
		return PressOnHeadset(face.Select(k.Face, k.States, stdout))
	}
	if active && hs.Present {
		switch {
		case !hs.Connected:
			return NoMic(k, stdout)
		case hs.Bluetooth:
			f := face.Select(k.Face, k.States, stdout)
			f.Tone, f.Icon, f.Sub, f.Badge, f.Blink = "bluetooth", config.BuiltinIcon("mic"), "Bluetooth", view.BadgeBluetooth, false
			return f
		case hs.Mic == provider.MicMuted:
			f := face.Select(k.Face, k.States, stdout)
			f.Tone, f.Icon, f.Sub, f.Badge = "alert", config.BuiltinIcon("mic-off"), "Headset", view.BadgeHeadset
			return f
		}
	}
	return KeyFace(k, stdout, missing, rec)
}

// KeyFace is the face of a command key that is not a headset key: NoMic
// while the input that "needs" names is not there (missing), else the
// CommandFace.
func KeyFace(k *config.CommandKey, stdout string, missing bool, rec provider.Recording) view.Face {
	if missing {
		return NoMic(k, stdout)
	}
	return CommandFace(k, stdout, rec)
}

// NoMic is the face of a mic key with no mic: dim, with the crossed-out
// mic and the word NO MIC. A program that records does not change it.
func NoMic(k *config.CommandKey, stdout string) view.Face {
	f := face.Select(k.Face, k.States, stdout)
	f.Tone, f.Icon, f.Sub, f.Blink = "dim", config.BuiltinIcon("mic-off"), "No mic", false
	return f
}

// CommandFace is the face of a command key: the face of the state that
// the status picks. With "recording", while the status picks the state
// "live", the face tells if a program records: green with the name of
// the program (LIVE when there is no name, or when the name is too
// wide), or grey with the word READY when nothing records.
func CommandFace(k *config.CommandKey, stdout string, rec provider.Recording) view.Face {
	f := face.Select(k.Face, k.States, stdout)
	if !k.Recording || face.SelectState(k.States, stdout) != "live" {
		return f
	}
	switch {
	case !rec.On:
		f.Tone, f.Sub = "idle", "Ready"
	case rec.App == "":
		f.Tone, f.Sub = "active", "Live"
	default:
		f.Tone, f.Sub, f.SubFallback = "active", rec.App, "Live"
	}
	return f
}

// PressOnHeadset is the face that the mic key flashes when a press
// cannot unmute the mic: the refused face, with the headset icon and
// PRESS ON HEADSET.
func PressOnHeadset(base view.Face) view.Face {
	f := Refused(base, "Press on headset")
	f.Icon = config.BuiltinIcon("headset")
	return f
}

// Refused gives the face of a press that did nothing: the FAILED face of
// the key (idle, with the warn border), with reason as the word in
// place of FAILED. It keeps the key's label and icon.
func Refused(base view.Face, reason string) view.Face {
	f := base
	f.Warn, f.Reason = true, reason
	f.Sub, f.SubFallback, f.Badge, f.Blink, f.Hold, f.RingTone = "", "", view.BadgeNone, false, 0, ""
	return f
}

// HeadsetOff is the face that the output key flashes when a press
// cannot switch the setup because the headset is off: the refused face,
// with the crossed-out headset and HEADSET OFF.
func HeadsetOff(base view.Face) view.Face {
	f := Refused(base, "Headset off")
	f.Icon = config.BuiltinIcon("headset-off")
	return f
}

// BluetoothMode is the face that the output key flashes when a press
// cannot switch the setup because the headset plays its Bluetooth link:
// the refused face, with the headset, the Bluetooth rune and BLUETOOTH.
func BluetoothMode(base view.Face) view.Face {
	f := Refused(base, "Bluetooth")
	f.Icon, f.Badge = config.BuiltinIcon("headset"), view.BadgeBluetooth
	return f
}
