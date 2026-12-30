package face_test

import (
	"encoding/json"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// keyOf makes a command key from a face and states, through the config
// checks, so the faces are what a config gives.
func keyOf(t *testing.T, base, states map[string]any) *config.CommandKey {
	t.Helper()
	k := map[string]any{"status": []string{"s"}, "states": states}
	for f, v := range base {
		k[f] = v
	}
	data, _ := json.Marshal(map[string]any{"version": 2, "keys": []any{k}})
	cfg, err := config.Parse(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Keys[0].(*config.CommandKey)
}

// The state's name picks the face state, else "default"; its fields
// fill {field}. There is no first-word rule.
func TestSelect(t *testing.T) {
	k := keyOf(t, map[string]any{"icon": "speaker", "label": "Speakers", "accent": "#112233"}, map[string]any{
		"Speakers": map[string]any{"sub": "Active", "tone": "active"},
		"muted":    map[string]any{"icon": "speaker-off", "sub": "Muted", "tone": "alert"},
		"live":     map[string]any{"sub": "{app}", "label": "{who}"},
		"default":  map[string]any{"sub": "Ready"},
	})
	if f := face.Select(k.Face, k.States, state.New("Speakers")); f.Sub != "Active" || f.Tone != "active" || f.Label != "Speakers" || f.Accent != "#112233" {
		t.Errorf("by name: %+v", f)
	}
	if f := face.Select(k.Face, k.States, state.New("Headset")); f.Sub != "Ready" || f.Tone != "idle" {
		t.Errorf("default: %+v", f)
	}
	if f := face.Select(k.Face, k.States, state.State{}); f.Sub != "Ready" {
		t.Errorf("no state: %+v", f)
	}
	if f := face.Select(k.Face, k.States, state.New("muted 100")); f.Sub != "Ready" {
		t.Errorf("no first-word rule: %+v", f)
	}
	if f := face.Select(k.Face, k.States, state.New("live", "app", " spotify ")); f.Sub != "spotify" || f.Label != "Speakers" {
		t.Errorf("a field fills; an empty label falls back: %+v", f)
	}
	if f := face.Select(k.Face, k.States, state.New("live")); f.Sub != "" || f.Label != "Speakers" {
		t.Errorf("empty field: %+v", f)
	}
}

func TestImage(t *testing.T) {
	k := keyOf(t, map[string]any{"image": "{art}"}, map[string]any{"a": map[string]any{}})
	if got := face.Image(k.Face, state.New("a", "art", "https://x/y.jpg")); got != "https://x/y.jpg" {
		t.Errorf("image %q", got)
	}
	if got := face.Image(k.Face, state.New("a")); got != "" || k.Face.ImageOverlay != face.DefaultImageOverlay {
		t.Errorf("no art: %q %v", got, k.Face.ImageOverlay)
	}
}

func TestMerge(t *testing.T) {
	a, b := "a", "b"
	base := face.Spec{Label: &a, Tone: "idle", Blink: true}
	if got := face.Merge(base, face.Spec{}); got != base {
		t.Errorf("an empty face changes nothing: %+v", got)
	}
	got := face.Merge(base, face.Spec{Label: &b, Tone: "on", BlinkSet: true})
	if *got.Label != "b" || got.Tone != "on" || got.Blink {
		t.Errorf("later fields win, and blink false turns the blink off: %+v", got)
	}
	if got := face.Merge(face.Spec{}, face.Spec{Blink: true}); !got.Blink {
		t.Errorf("blink: %+v", got)
	}
}

func TestFirstTone(t *testing.T) {
	if got := face.FirstTone("", "on"); got != "on" {
		t.Errorf("got %q", got)
	}
	if got := face.FirstTone("", ""); got != "idle" {
		t.Errorf("got %q", got)
	}
}

// The words of a source and of the work need no entry in the config. An entry
// changes only what it gives.
func TestTheBuiltInStates(t *testing.T) {
	as := func(name, means string) state.State { return state.State{Name: name, As: means} }
	ready := keyOf(t, nil, map[string]any{"ready": map[string]any{"tone": "dim"}})
	idle := keyOf(t, nil, map[string]any{"default": map[string]any{"sub": "Idle"}})
	named := keyOf(t, nil, map[string]any{"warming": map[string]any{"sub": "On"}, "absent": map[string]any{"sub": "Gone"}})
	none := keyOf(t, nil, map[string]any{})
	for _, c := range []struct {
		name      string
		key       *config.CommandKey
		s         state.State
		sub, tone string
	}{
		{"standby", none, as("standby", ""), view.StandbyWord, "dim"},
		{"absent means standby", none, as("absent", "standby"), view.StandbyWord, "dim"},
		{"ready", none, as("ready", ""), view.ReadyWord, "idle"},
		{"on means ready", ready, as("on", "ready"), view.ReadyWord, "dim"},
		{"a switch that is on", none, as("on", ""), "", "idle"},
		{"live", none, as("live", ""), view.LiveWord, "active"},
		{"offline", none, as("offline", ""), view.OfflineWord, "dim"},
		{"failed", none, as("failed", ""), view.FailedWord, "idle"},
		{"running", idle, as("running", ""), view.RunningWord, theme.RunningTone},
		{"warming", idle, as("warming", ""), view.RunningWord, theme.RunningTone},
		{"a camera that starts", idle, state.State{Name: "starting", Busy: true}, view.RunningWord, theme.RunningTone},
		{"default before standby", idle, as("absent", "standby"), "Idle", "idle"},
		{"an entry of a word", named, as("warming", ""), "On", theme.RunningTone},
		{"an entry of its own", named, as("absent", "standby"), "Gone", "idle"},
		{"no state", none, state.State{}, "", "idle"},
	} {
		if f := face.Select(c.key.Face, c.key.States, c.s); f.Sub != c.sub || f.Tone != c.tone {
			t.Errorf("%s: %q in %q, want %q in %q", c.name, f.Sub, f.Tone, c.sub, c.tone)
		}
	}
}
