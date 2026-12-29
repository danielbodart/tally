package status

import (
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

func outputKey(t *testing.T) *config.CommandKey {
	t.Helper()
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"icon": "headset", "label": "Headset", "status": ["s"],
		"states": {"Arctis live": {"sub": "Active", "tone": "active"},
		           "Arctis muted": {"icon": "headset-off", "sub": "Muted", "tone": "alert"}, "default": {"sub": "Ready"}},
		"headset": {"role": "output"}}]}`), nil)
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
	f := HeadsetFace(k, state.New("Arctis muted"), hs)
	if f.Tone != "alert" || f.Sub != "Muted" || f.Badge != view.BadgeBattery || f.Battery.Percent != 66 {
		t.Errorf("muted output: %+v", f)
	}
	if f := HeadsetFace(k, state.New("Speakers live"), hs); f.Tone != "idle" || f.Sub != "Ready" || f.Badge != view.BadgeBattery {
		t.Errorf("ready: %+v", f)
	}
	bt := hs
	bt.Bluetooth = true
	if f := HeadsetFace(k, state.New("Speakers live"), bt); f.Tone != "bluetooth-idle" || f.Sub != "Bluetooth" {
		t.Errorf("Bluetooth, not active: %+v", f)
	}
	// In Bluetooth mode the icon is the key's, not the muted output's.
	if f := HeadsetFace(k, state.New("Arctis muted"), bt); f.Tone != "bluetooth" || f.Icon != k.Face.Icon {
		t.Errorf("Bluetooth, active: %+v", f)
	}
	// Without the dongle, the face of the status only.
	if f := HeadsetFace(k, state.New("Arctis live"), provider.HeadsetState{}); f != face.Select(k.Face, k.States, state.New("Arctis live")) {
		t.Errorf("no dongle: %+v", f)
	}
	unknown := hs
	unknown.Battery = -1
	if f := HeadsetFace(k, state.New("Arctis live"), unknown); f.Badge != view.BadgeNone {
		t.Errorf("battery not known: %+v", f)
	}
}

func micKey(t *testing.T, recording bool) *config.CommandKey {
	t.Helper()
	rec := ""
	if recording {
		rec = `, "recording": true`
	}
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"icon": "mic", "label": "Mic", "status": ["s"],
		"states": {"live": {"sub": "Live", "tone": "live"}, "muted": {"icon": "mic-off", "sub": "Muted", "tone": "alert"}},
		"headset": {"role": "mic"}`+rec+`}, {"status": ["o"], "headset": {"role": "output"}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Keys[0].(*config.CommandKey)
}

func TestMicFaces(t *testing.T) {
	rec := micKey(t, true)
	plain := micKey(t, false)
	on := provider.HeadsetState{Present: true, Connected: true, Battery: 66, Mic: provider.MicLive}
	with := func(f func(*provider.HeadsetState)) provider.HeadsetState { s := on; f(&s); return s }
	firefox := provider.Recording{On: true, App: "Firefox"}
	type want struct {
		tone, sub, fallback, icon string
		badge                     view.BadgeKind
	}
	for _, c := range []struct {
		name    string
		k       *config.CommandKey
		output  string
		hs      provider.HeadsetState
		active  bool
		missing bool
		rec     provider.Recording
		want    want
	}{
		{"a program records", rec, "live\nlevel=80", on, true, false, firefox, want{"active", "Firefox", "Live", "mic", view.BadgeNone}},
		{"a program with no name", rec, "live\nlevel=80", on, true, false, provider.Recording{On: true}, want{"active", "Live", "", "mic", view.BadgeNone}},
		{"nothing records", rec, "live\nlevel=80", on, true, false, provider.Recording{}, want{"idle", "Ready", "", "mic", view.BadgeNone}},
		{"muted on the deck: no name", rec, "muted\nlevel=80", on, true, false, firefox, want{"alert", "Muted", "", "mic-off", view.BadgeNone}},
		{"muted on the headset", rec, "muted\nlevel=80", with(func(s *provider.HeadsetState) { s.Mic = provider.MicMuted }), true, false, firefox,
			want{"alert", "Headset", "", "mic-off", view.BadgeHeadset}},
		{"Bluetooth", rec, "live\nlevel=80", with(func(s *provider.HeadsetState) { s.Bluetooth = true }), true, false, firefox,
			want{"bluetooth", "Bluetooth", "", "mic", view.BadgeBluetooth}},
		{"Bluetooth, the headset is not the setup", rec, "live\nlevel=80", with(func(s *provider.HeadsetState) { s.Bluetooth = true }), false, false, firefox,
			want{"active", "Firefox", "Live", "mic", view.BadgeNone}},
		{"the headset off", rec, "live\nlevel=80", provider.HeadsetState{Present: true, Battery: -1}, true, false, firefox,
			want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		// "needs": the input is not there. It wins over a program that
		// records on the virtual input, but not over the headset's faces.
		{"the input is not there", rec, "live\nlevel=80", on, false, true, firefox, want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		{"the input is not there, muted", rec, "muted\nlevel=80", on, false, true, firefox, want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		{"the input is not there, but the headset switch mutes", rec, "muted\nlevel=80", with(func(s *provider.HeadsetState) { s.Mic = provider.MicMuted }), true, true, firefox,
			want{"alert", "Headset", "", "mic-off", view.BadgeHeadset}},
		{"the input is not there, the headset in Bluetooth", rec, "live\nlevel=80", with(func(s *provider.HeadsetState) { s.Bluetooth = true }), true, true, firefox,
			want{"bluetooth", "Bluetooth", "", "mic", view.BadgeBluetooth}},
		{"the input is not there, the headset is active and live", rec, "live\nlevel=80", on, true, true, firefox, want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		{"no recording field", plain, "live\nlevel=80", on, true, false, firefox, want{"live", "Live", "", "mic", view.BadgeNone}},
	} {
		f := MicFace(c.k, command.Parse(c.output), c.hs, c.active, false, c.missing, c.rec)
		icon := ""
		for _, n := range []string{"mic", "mic-off"} {
			if f.Icon != nil && *f.Icon == *config.BuiltinIcon(n) {
				icon = n
			}
		}
		got := want{f.Tone, f.Sub, f.SubFallback, icon, f.Badge}
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestCommandFaceWithoutTheHeadset(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"label": "Mic", "status": ["s"], "recording": true,
		"states": {"live": {"sub": "Live", "tone": "live"}, "muted": {"sub": "Muted", "tone": "alert"}}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[0].(*config.CommandKey)
	if f := CommandFace(k, state.New("live"), provider.Recording{On: true, App: "Slack"}); f.Tone != "active" || f.Sub != "Slack" {
		t.Errorf("Slack records: %+v", f)
	}
	if f := CommandFace(k, state.New("muted"), provider.Recording{On: true, App: "Slack"}); f != face.Select(k.Face, k.States, state.New("muted")) {
		t.Errorf("muted: %+v", f)
	}
}

func TestKeyFaceWithAMissingInput(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"icon": "mic", "label": "Mic", "status": ["s"], "recording": true,
		"states": {"live": {"sub": "Live", "tone": "live"}}, "needs": {"virtual": "raw"}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[0].(*config.CommandKey)
	rec := provider.Recording{On: true, App: "Firefox"}
	if f := KeyFace(k, state.New("live"), true, rec); f.Tone != "dim" || f.Sub != "No mic" || f.Icon != config.BuiltinIcon("mic-off") {
		t.Errorf("missing: %+v", f)
	}
	if f := KeyFace(k, state.New("live"), false, rec); f.Tone != "active" || f.Sub != "Firefox" {
		t.Errorf("there: %+v", f)
	}
}

// A blinking state blinks with the battery, but not when tally shows the
// headset off or in Bluetooth mode: the state does not show then.
func TestBlinkOfTheHeadsetFaces(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"icon": "headset", "label": "Headset", "status": ["s"],
		"states": {"Arctis muted": {"icon": "headset-off", "sub": "Muted", "tone": "alert", "blink": true}},
		"headset": {"role": "output"}},
		{"icon": "mic", "label": "Mic", "status": ["m"], "headset": {"role": "mic"},
		"states": {"muted": {"icon": "mic-off", "sub": "Muted", "tone": "alert", "blink": true}}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	out, mic := cfg.Keys[0].(*config.CommandKey), cfg.Keys[1].(*config.CommandKey)
	hs := provider.HeadsetState{Present: true, Connected: true, Battery: 66}
	if f := HeadsetFace(out, state.New("Arctis muted"), hs); !f.Blink || f.Tone != "alert" {
		t.Errorf("muted output: %+v", f)
	}
	bt := hs
	bt.Bluetooth = true
	if f := HeadsetFace(out, state.New("Arctis muted"), bt); f.Blink {
		t.Errorf("Bluetooth blinks: %+v", f)
	}
	if f := HeadsetFace(out, state.New("Arctis muted"), provider.HeadsetState{Present: true}); f.Blink {
		t.Errorf("off blinks: %+v", f)
	}
	if f := MicFace(mic, state.New("muted"), hs, false, false, false, provider.Recording{}); !f.Blink {
		t.Errorf("muted mic: %+v", f)
	}
	if f := MicFace(mic, state.New("muted"), hs, false, false, true, provider.Recording{}); f.Blink {
		t.Errorf("no mic blinks: %+v", f)
	}
	if f := MicFace(mic, state.New("muted"), hs, false, true, false, provider.Recording{}); f.Blink {
		t.Errorf("press on headset blinks: %+v", f)
	}
}

func TestAtemBlackBlinks(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"kind": "atem-fade-to-black", "host": "h", "states": {"black": {"blink": true}}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[0].(*config.AtemKey)
	if f := AtemFace(k, provider.FadeBlack); !f.Blink || f.Tone != "alert" || f.Sub != "Black" {
		t.Errorf("black: %+v", f)
	}
	if f := AtemFace(k, provider.FadeLive); f.Blink {
		t.Errorf("live blinks: %+v", f)
	}
}
