package status

import (
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/modules/audio"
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
	f := HeadsetFace(k, sel(k, state.New("Arctis muted")), state.New("Arctis muted"), hs)
	if f.Tone != "alert" || f.Sub != "Muted" || f.Badge != view.BadgeBattery || f.Battery.Percent != 66 {
		t.Errorf("muted output: %+v", f)
	}
	if f := HeadsetFace(k, sel(k, state.New("Speakers live")), state.New("Speakers live"), hs); f.Tone != "idle" || f.Sub != "Ready" || f.Badge != view.BadgeBattery {
		t.Errorf("ready: %+v", f)
	}
	bt := hs
	bt.Bluetooth = true
	if f := HeadsetFace(k, sel(k, state.New("Speakers live")), state.New("Speakers live"), bt); f.Tone != "bluetooth-idle" || f.Sub != "Bluetooth" {
		t.Errorf("Bluetooth, not active: %+v", f)
	}
	// In Bluetooth mode the icon is the key's, not the muted output's.
	if f := HeadsetFace(k, sel(k, state.New("Arctis muted")), state.New("Arctis muted"), bt); f.Tone != "bluetooth" || f.Icon != k.Face.Icon {
		t.Errorf("Bluetooth, active: %+v", f)
	}
	// Without the dongle, the face of the status only.
	if f := HeadsetFace(k, sel(k, state.New("Arctis live")), state.New("Arctis live"), provider.HeadsetState{}); f != face.Select(k.Face, k.States, state.New("Arctis live")) {
		t.Errorf("no dongle: %+v", f)
	}
	unknown := hs
	unknown.Battery = -1
	if f := HeadsetFace(k, sel(k, state.New("Arctis live")), state.New("Arctis live"), unknown); f.Badge != view.BadgeNone {
		t.Errorf("battery not known: %+v", f)
	}
}

func micKey(t *testing.T) *config.CommandKey {
	t.Helper()
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"icon": "mic", "label": "Mic", "status": ["s"],
		"states": {"live": {"sub": "Live", "tone": "live"}, "muted": {"icon": "mic-off", "sub": "Muted", "tone": "alert"}},
		"headset": {"role": "mic"}}, {"status": ["o"], "headset": {"role": "output"}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Keys[0].(*config.CommandKey)
}

// sel is the face of a state, with no overlay.
func sel(k *config.CommandKey, st state.State) view.Face { return face.Select(k.Face, k.States, st) }

// overOf is the face with the overlays of the audio module: NO MIC
// while the input is missing, else with recording the program that
// records while the key is live.
func overOf(k *config.CommandKey, st state.State, recording, missing bool, rec audio.Recording) view.Face {
	f := sel(k, st)
	switch {
	case missing:
		return NoMic(k, st)
	case recording && st.Name == "live":
		return audio.RecordingFace(f, audio.RecordingState(rec))
	}
	return f
}

// The headset faces of the mic key come over the overlays of the other
// modules.
func TestMicFaces(t *testing.T) {
	k := micKey(t)
	on := provider.HeadsetState{Present: true, Connected: true, Battery: 66, Mic: provider.MicLive}
	with := func(f func(*provider.HeadsetState)) provider.HeadsetState { s := on; f(&s); return s }
	firefox := audio.Recording{On: true, App: "Firefox"}
	type want struct {
		tone, sub, fallback, icon string
		badge                     view.BadgeKind
	}
	for _, c := range []struct {
		name      string
		recording bool
		output    string
		hs        provider.HeadsetState
		active    bool
		missing   bool
		rec       audio.Recording
		want      want
	}{
		{"a program records", true, "live\nlevel=80", on, true, false, firefox, want{"active", "Firefox", "Live", "mic", view.BadgeNone}},
		{"a program with no name", true, "live\nlevel=80", on, true, false, audio.Recording{On: true}, want{"active", "Live", "", "mic", view.BadgeNone}},
		{"nothing records", true, "live\nlevel=80", on, true, false, audio.Recording{}, want{"idle", "Ready", "", "mic", view.BadgeNone}},
		{"muted on the deck: no name", true, "muted\nlevel=80", on, true, false, firefox, want{"alert", "Muted", "", "mic-off", view.BadgeNone}},
		{"muted on the headset", true, "muted\nlevel=80", with(func(s *provider.HeadsetState) { s.Mic = provider.MicMuted }), true, false, firefox,
			want{"alert", "Headset", "", "mic-off", view.BadgeHeadset}},
		{"Bluetooth", true, "live\nlevel=80", with(func(s *provider.HeadsetState) { s.Bluetooth = true }), true, false, firefox,
			want{"bluetooth", "Bluetooth", "", "mic", view.BadgeBluetooth}},
		{"Bluetooth, the headset is not the setup", true, "live\nlevel=80", with(func(s *provider.HeadsetState) { s.Bluetooth = true }), false, false, firefox,
			want{"active", "Firefox", "Live", "mic", view.BadgeNone}},
		{"the headset off", true, "live\nlevel=80", provider.HeadsetState{Present: true, Battery: -1}, true, false, firefox,
			want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		// The input is not there. NO MIC wins over a program that records
		// on the virtual input, but not over the headset's faces.
		{"the input is not there", true, "live\nlevel=80", on, false, true, firefox, want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		{"the input is not there, muted", true, "muted\nlevel=80", on, false, true, firefox, want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		{"the input is not there, but the headset switch mutes", true, "muted\nlevel=80", with(func(s *provider.HeadsetState) { s.Mic = provider.MicMuted }), true, true, firefox,
			want{"alert", "Headset", "", "mic-off", view.BadgeHeadset}},
		{"the input is not there, the headset in Bluetooth", true, "live\nlevel=80", with(func(s *provider.HeadsetState) { s.Bluetooth = true }), true, true, firefox,
			want{"bluetooth", "Bluetooth", "", "mic", view.BadgeBluetooth}},
		{"the input is not there, the headset is active and live", true, "live\nlevel=80", on, true, true, firefox, want{"dim", "No mic", "", "mic-off", view.BadgeNone}},
		{"no recording", false, "live\nlevel=80", on, true, false, firefox, want{"live", "Live", "", "mic", view.BadgeNone}},
	} {
		st := command.Parse(c.output)
		f := MicFace(k, st, c.hs, c.active, false, overOf(k, st, c.recording, c.missing, c.rec))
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
	if f := HeadsetFace(out, sel(out, state.New("Arctis muted")), state.New("Arctis muted"), hs); !f.Blink || f.Tone != "alert" {
		t.Errorf("muted output: %+v", f)
	}
	bt := hs
	bt.Bluetooth = true
	if f := HeadsetFace(out, sel(out, state.New("Arctis muted")), state.New("Arctis muted"), bt); f.Blink {
		t.Errorf("Bluetooth blinks: %+v", f)
	}
	if f := HeadsetFace(out, sel(out, state.New("Arctis muted")), state.New("Arctis muted"), provider.HeadsetState{Present: true}); f.Blink {
		t.Errorf("off blinks: %+v", f)
	}
	muted := state.New("muted")
	if f := MicFace(mic, muted, hs, false, false, sel(mic, muted)); !f.Blink {
		t.Errorf("muted mic: %+v", f)
	}
	off := provider.HeadsetState{Present: true, Battery: -1}
	if f := MicFace(mic, muted, off, true, false, sel(mic, muted)); f.Blink {
		t.Errorf("no mic blinks: %+v", f)
	}
	if f := MicFace(mic, muted, hs, false, true, sel(mic, muted)); f.Blink {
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
