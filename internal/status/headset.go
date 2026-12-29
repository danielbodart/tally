package status

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

// The faces of the keys that use the headset. See the "headset" object
// in the README.

// HeadsetActive tells if the state of the output key picks a state
// other than "default": the headset is then the active setup.
func HeadsetActive(k *config.CommandKey, st state.State) bool {
	s := face.SelectState(k.States, st)
	return s != "" && s != "default"
}

// HeadsetFace is the face of the output key, over f: the face of the
// state st with the overlays of the modules. Without the dongle, it is
// f. With the headset off, it is dim with the word OFF. In Bluetooth
// mode, it is blue with the word BLUETOOTH and the Bluetooth rune: blue
// and dark text when the setup is active, dark blue when not. Else it is
// f with the battery: a badge in the corner, and the percent after the
// state word.
func HeadsetFace(k *config.CommandKey, f view.Face, st state.State, hs provider.HeadsetState) view.Face {
	switch {
	case !hs.Present:
	case !hs.Connected:
		f.Tone, f.Icon, f.Sub, f.Blink = "dim", config.BuiltinIcon("headset-off"), "Off", false
	case hs.Bluetooth:
		f.Tone, f.Sub, f.Badge, f.Blink = "bluetooth-idle", "Bluetooth", view.BadgeBluetooth, false
		if HeadsetActive(k, st) {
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
// HEADSET and a headset badge. Else, and with flash off, it is over: the
// face of the state with the overlays of the modules, such as NO MIC of
// the audio module. With flash on, it is PRESS ON HEADSET: a press on
// the deck cannot unmute the switch.
func MicFace(k *config.CommandKey, st state.State, hs provider.HeadsetState, active, flash bool, over view.Face) view.Face {
	if flash {
		return PressOnHeadset(face.Select(k.Face, k.States, st))
	}
	if active && hs.Present {
		switch {
		case !hs.Connected:
			return NoMic(k, st)
		case hs.Bluetooth:
			f := face.Select(k.Face, k.States, st)
			f.Tone, f.Icon, f.Sub, f.Badge, f.Blink = "bluetooth", config.BuiltinIcon("mic"), "Bluetooth", view.BadgeBluetooth, false
			return f
		case hs.Mic == provider.MicMuted:
			f := face.Select(k.Face, k.States, st)
			f.Tone, f.Icon, f.Sub, f.Badge = "alert", config.BuiltinIcon("mic-off"), "Headset", view.BadgeHeadset
			return f
		}
	}
	return over
}

// NoMic is the face of a mic key when the headset is off: dim, with the
// crossed-out mic and the word NO MIC.
func NoMic(k *config.CommandKey, st state.State) view.Face {
	f := face.Select(k.Face, k.States, st)
	f.Tone, f.Icon, f.Sub, f.Blink = "dim", config.BuiltinIcon("mic-off"), "No mic", false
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
