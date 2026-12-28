package status

import (
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

func outputKey(t *testing.T) *config.CommandKey {
	t.Helper()
	cfg, err := config.Parse([]byte(`{"keys": [{"icon": "headset", "label": "Headset", "status": ["s"],
		"states": {"Arctis live": {"sub": "Active", "tone": "active"},
		           "Arctis muted": {"icon": "headset-off", "sub": "Muted", "tone": "alert"}, "default": {"sub": "Ready"}},
		"headset": {"role": "output"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Keys[0].(*config.CommandKey)
}

func TestBatteryLevels(t *testing.T) {
	h := config.Headset{Role: config.HeadsetOutput, BatteryLow: 25, BatteryCritical: 12}
	for _, c := range []struct {
		pct  int
		want view.BatteryLevel
	}{{100, view.BatteryOK}, {26, view.BatteryOK}, {25, view.BatteryLow}, {13, view.BatteryLow}, {12, view.BatteryCritical}, {0, view.BatteryCritical}} {
		if got := BatteryOf(provider.HeadsetState{Battery: c.pct}, h).Level; got != c.want {
			t.Errorf("%d%%: level %d, want %d", c.pct, got, c.want)
		}
	}
	if !BatteryOf(provider.HeadsetState{Battery: 50, Charge: provider.ChargeCharging}, h).Charging {
		t.Error("not charging")
	}
}

func TestHeadsetFaces(t *testing.T) {
	k := outputKey(t)
	hs := provider.HeadsetState{Present: true, Connected: true, Battery: 66, Charge: provider.ChargeBattery}
	// The muted output keeps its face and gets the battery.
	f := HeadsetFace(k, "Arctis muted", hs)
	if f.Tone != "alert" || f.Sub != "Muted" || f.Badge != view.BadgeBattery || f.Battery.Percent != 66 {
		t.Errorf("muted output: %+v", f)
	}
	if f := HeadsetFace(k, "Speakers live", hs); f.Tone != "idle" || f.Sub != "Ready" || f.Badge != view.BadgeBattery {
		t.Errorf("ready: %+v", f)
	}
	bt := hs
	bt.Bluetooth = true
	if f := HeadsetFace(k, "Speakers live", bt); f.Tone != "bluetooth-idle" || f.Sub != "Bluetooth" {
		t.Errorf("Bluetooth, not active: %+v", f)
	}
	// In Bluetooth mode the icon is the key's, not the muted output's.
	if f := HeadsetFace(k, "Arctis muted", bt); f.Tone != "bluetooth" || f.Icon != k.Face.Icon {
		t.Errorf("Bluetooth, active: %+v", f)
	}
	// Without the dongle, the face of the status only.
	if f := HeadsetFace(k, "Arctis live", provider.HeadsetState{}); f != SelectFace(k.Face, k.States, "Arctis live") {
		t.Errorf("no dongle: %+v", f)
	}
	unknown := hs
	unknown.Battery = -1
	if f := HeadsetFace(k, "Arctis live", unknown); f.Badge != view.BadgeNone {
		t.Errorf("battery not known: %+v", f)
	}
}
