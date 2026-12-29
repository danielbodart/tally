package status

import (
	"encoding/json"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/view"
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
