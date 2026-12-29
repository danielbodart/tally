package face_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/view"
)

// vectors are the face cases of vectors/status.json.
type vectors struct {
	OutputLines []struct {
		Stdout *string
		Lines  []string
	}
	SelectFace []struct {
		Name   string
		Base   map[string]any
		States map[string]any
		Stdout *string
		Face   map[string]any
	}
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

func TestOutputLines(t *testing.T) {
	for _, c := range load(t).OutputLines {
		got := face.OutputLines(str(c.Stdout))
		if strings.Join(got, "|") != strings.Join(c.Lines, "|") || len(got) != len(c.Lines) {
			t.Errorf("%q: got %q, want %q", str(c.Stdout), got, c.Lines)
		}
	}
}

// keyOf makes a command key from a face and states, through the config
// checks, so the faces are what a config gives.
func keyOf(t *testing.T, base, states map[string]any) *config.CommandKey {
	t.Helper()
	k := map[string]any{"status": []string{"s"}, "states": states}
	for f, v := range base {
		k[f] = v
	}
	data, _ := json.Marshal(map[string]any{"keys": []any{k}})
	cfg, err := config.Parse(data)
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

func TestSelectFace(t *testing.T) {
	for _, c := range load(t).SelectFace {
		k := keyOf(t, c.Base, c.States)
		got := faceJS(face.Select(k.Face, k.States, str(c.Stdout)))
		if !same(got, c.Face) {
			t.Errorf("%s %q: got %v, want %v", c.Name, str(c.Stdout), got, c.Face)
		}
	}
}

// The tests of test/state.test.ts.

func TestStateTests(t *testing.T) {
	k := keyOf(t, map[string]any{"icon": "speaker", "label": "Speakers"}, map[string]any{
		"Speakers": map[string]any{"sub": "Active", "tone": "active"},
		"muted":    map[string]any{"icon": "speaker-off", "sub": "Muted", "tone": "alert"},
		"live":     map[string]any{"sub": "{1}"},
		"default":  map[string]any{"sub": "Ready"},
	})
	if f := face.Select(k.Face, k.States, "Speakers\n"); f.Sub != "Active" || f.Tone != "active" || f.Label != "Speakers" {
		t.Errorf("exact line: %+v", f)
	}
	if f := face.Select(k.Face, k.States, "Headset\n"); f.Sub != "Ready" || f.Tone != "idle" {
		t.Errorf("default: %+v", f)
	}
	if f := face.Select(k.Face, k.States, ""); f.Sub != "Ready" {
		t.Errorf("no output: %+v", f)
	}
	if f := face.Select(k.Face, k.States, "muted 100"); f.Sub != "Muted" || f.Icon != config.BuiltinIcon("speaker-off") {
		t.Errorf("first word: %+v", f)
	}
	if f := face.Select(k.Face, k.States, "live\nspotify"); f.Sub != "spotify" {
		t.Errorf("placeholder: %+v", f)
	}
	if f := face.Select(k.Face, k.States, "live"); f.Sub != "" || f.Label != "Speakers" {
		t.Errorf("empty placeholder: %+v", f)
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
