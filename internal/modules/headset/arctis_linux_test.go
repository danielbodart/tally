package headset

import (
	"testing"

	"github.com/danielbodart/tally/internal/driver/arctis"
)

// Each value of the driver maps to the value of the same meaning, not
// to the value at the same place.
func TestEveryDriverValueMaps(t *testing.T) {
	charges := map[arctis.Charge]Charge{
		arctis.ChargeUnknown:  ChargeUnknown,
		arctis.ChargeCharging: ChargeCharging,
		arctis.ChargePlugged:  ChargePlugged,
		arctis.ChargeBattery:  ChargeBattery,
	}
	for d, want := range charges {
		if got := chargeOf(d); got != want {
			t.Errorf("charge %d: %d, want %d", d, got, want)
		}
	}
	// A value that the driver does not know yet is unknown.
	if got := chargeOf(arctis.ChargeBattery + 1); got != ChargeUnknown {
		t.Errorf("a new charge: %d", got)
	}
	mics := map[arctis.MicSwitch]MicSwitch{
		arctis.MicUnknown: MicUnknown,
		arctis.MicLive:    MicLive,
		arctis.MicMuted:   MicMuted,
	}
	for d, want := range mics {
		if got := micOf(d); got != want {
			t.Errorf("mic %d: %d, want %d", d, got, want)
		}
	}
	if got := micOf(arctis.MicMuted + 1); got != MicUnknown {
		t.Errorf("a new mic: %d", got)
	}
	s := stateOf(arctis.State{Present: true, Connected: true, Battery: 40, Charge: arctis.ChargePlugged, Mic: arctis.MicMuted,
		Bluetooth: true, ModeKnown: true, Mix: arctis.ChatMix{Known: true, Game: 100, Chat: 30}})
	want := State{Present: true, Connected: true, Battery: 40, Charge: ChargePlugged, Mic: MicMuted,
		Bluetooth: true, ModeKnown: true, Mix: ChatMix{Known: true, Game: 100, Chat: 30}}
	if s != want {
		t.Errorf("state %+v, want %+v", s, want)
	}
}
