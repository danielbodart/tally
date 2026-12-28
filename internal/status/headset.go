package status

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

// The faces of the keys that use the headset. See the "headset" object
// in the README.

// HeadsetActive tells if the status output of the output key picks a
// state other than "default": the headset is then the active setup.
func HeadsetActive(k *config.CommandKey, stdout string) bool {
	s := SelectState(k.States, stdout)
	return s != "" && s != "default"
}

// HeadsetFace is the face of the output key. Without the dongle, it is
// the face of the status. With the headset off, it is dim with the word
// OFF. In Bluetooth mode, it is blue with the word BLUETOOTH and the
// Bluetooth rune: blue and dark text when the setup is active, dark blue
// when not. Else it is the face of the status with the battery: a badge
// in the corner, and the percent after the state word.
func HeadsetFace(k *config.CommandKey, stdout string, hs provider.HeadsetState) view.Face {
	f := SelectFace(k.Face, k.States, stdout)
	switch {
	case !hs.Present:
	case !hs.Connected:
		f.Tone, f.Icon, f.Sub = "dim", config.BuiltinIcon("headset-off"), "Off"
	case hs.Bluetooth:
		f.Tone, f.Sub, f.Badge = "bluetooth-idle", "Bluetooth", view.BadgeBluetooth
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
// with the word NO MIC; with the switch on the headset muted, it is red
// with the word HEADSET and a headset badge. Else, and with flash
// off, it is the face of the status. With flash on, it is PRESS ON
// HEADSET: a press on the deck cannot unmute the switch.
func MicFace(k *config.CommandKey, stdout string, hs provider.HeadsetState, active, flash bool) view.Face {
	if flash {
		return PressOnHeadset()
	}
	f := SelectFace(k.Face, k.States, stdout)
	if !active || !hs.Present {
		return f
	}
	switch {
	case !hs.Connected:
		f.Tone, f.Icon, f.Sub = "dim", config.BuiltinIcon("mic-off"), "No mic"
	case hs.Mic == provider.MicMuted:
		f.Tone, f.Icon, f.Sub, f.Badge = "alert", config.BuiltinIcon("mic-off"), "Headset", view.BadgeHeadset
	}
	return f
}

// PressOnHeadset is the face that the mic key flashes when a press
// cannot unmute the mic: red, with the headset and PRESS ON / HEADSET.
func PressOnHeadset() view.Face {
	return view.Face{Tone: "alert", Icon: config.BuiltinIcon("headset"), Lines: [2]string{"Press on", "Headset"}}
}
