package status

import (
	"encoding/json"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

type vectors struct {
	AtemFaces map[string]map[string]string
}

func load(t *testing.T) vectors {
	var v vectors
	golden.JSON(t, "vectors/status.json", &v)
	return v
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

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

// faceJS gives a view face as the TS KeyFace was written in the vectors.
func faceJS(f view.Face) map[string]any {
	out := map[string]any{"tone": f.Tone}
	if f.Icon != nil {
		for _, n := range []string{"speaker", "speaker-off", "headset", "headset-off", "camera", "camera-off",
			"pause", "play", "previous", "next", "fade-to-black", "mic", "mic-off"} {
			if config.BuiltinIcon(n) == f.Icon {
				out["icon"] = n
			}
		}
	}
	if f.Label != "" {
		out["label"] = f.Label
	}
	if f.Sub != "" {
		out["sub"] = f.Sub
	}
	return out
}

func same(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestFaceTables(t *testing.T) {
	v := load(t)
	for state, w := range v.AtemFaces {
		f := atemFaces[provider.FadeState(state)]
		if str(f.Sub) != w["sub"] || f.Tone != w["tone"] || f.Icon != nil || f.Label != nil {
			t.Errorf("atem %s: got %+v, want %v", state, f, w)
		}
	}
}

func TestAtemFace(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"version": 2, "keys": [{"kind": "atem-fade-to-black", "host": "h"},
		{"kind": "atem-fade-to-black", "host": "h", "label": "FTB {state}", "states": {"live": {"tone": "on"}, "default": {"sub": "D"}}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[0].(*config.AtemKey)
	for state, want := range map[provider.FadeState][2]string{
		provider.FadeLive: {"Live", "idle"}, provider.FadeBlack: {"Black", "alert"},
		provider.FadeTransition: {"Fading", "pending"}, provider.FadeOffline: {"Offline", "dim"},
	} {
		f := AtemFace(k, state)
		if f.Sub != want[0] || f.Tone != want[1] || f.Label != "Fade to black" || f.Icon != config.BuiltinIcon("fade-to-black") {
			t.Errorf("%s: %+v", state, f)
		}
	}
	k = cfg.Keys[1].(*config.AtemKey)
	if f := AtemFace(k, provider.FadeLive); f.Tone != "on" || f.Sub != "Live" || f.Label != "FTB live" {
		t.Errorf("own state: %+v", f)
	}
	if f := AtemFace(k, provider.FadeBlack); f.Sub != "Black" {
		t.Errorf("default is not used: %+v", f)
	}
}
