package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/view"
)

// readGolden decodes a golden JSON file with this package's reader, so
// that the key order of "parsed" is kept.
func readGolden(t *testing.T, name string) any {
	t.Helper()
	v, err := jsonx.Parse(string(golden.Read(t, name)))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

func TestGoldenCases(t *testing.T) {
	cases := readGolden(t, "config/cases.json").([]any)
	if len(cases) < 4000 {
		t.Fatalf("only %d cases", len(cases))
	}
	var bad int
	for _, c := range cases {
		o := c.(*jsonx.Object)
		name := o.Get("name").(string)
		text := o.Get("json").(string)
		cfg, err := Parse([]byte(text))
		if want, ok := o.Get("error").(string); ok {
			want = withTheme(want)
			if err == nil || err.Error() != want {
				bad++
				if bad < 20 {
					t.Errorf("%s: %s\n got  %v\n want %s", name, text, err, want)
				}
			}
			continue
		}
		if err != nil {
			bad++
			t.Errorf("%s: %s\n got %v, want a config", name, text, err)
			continue
		}
		want := o.Get("parsed")
		if name == "proto key" {
			// The TS lost the state "__proto__". Go keeps it: the one
			// planned difference.
			want = patchProto(want)
		}
		if d := diff(toJS(cfg), want, "parsed"); d != "" {
			bad++
			if bad < 20 {
				t.Errorf("%s: %s\n %s", name, text, d)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d cases differ", bad, len(cases))
	}
}

// withTheme adds the fields that came after the port to the lists of
// known fields in a TS message: "theme" and "sleep" at the top level,
// "headset" (and "recording" of a command key) in a command key and a
// dial, "longPress" and "doubleTap" in a command and a media key, the
// kind "camera", "accent" in a face, and "blink" in a state. They are
// the one planned change of a message.
func withTheme(msg string) string {
	const face = "icon, label, sub, tone"
	if strings.HasSuffix(msg, face) && strings.Contains(msg, "expected one of kind, ") {
		msg += ", accent"
	}
	return withFields(msg)
}

func withFields(msg string) string {
	const fields = "expected one of $schema, brightness, keyArea, keys, dials"
	if strings.HasPrefix(msg, "config.") && strings.HasSuffix(msg, fields) && strings.Count(msg, ".") == 1 {
		return msg + ", theme, sleep"
	}
	const command = "expected one of kind, press, status, states, refresh, icon, label, sub, tone, accent"
	if strings.HasSuffix(msg, command) {
		return strings.TrimSuffix(msg, command) + "expected one of kind, press, longPress, doubleTap, status, states, refresh, headset, recording, needs, icon, label, sub, tone, accent"
	}
	const media = "expected one of kind, press, status, states, refresh, art, artOverlay, hosts, icon, label, sub, tone, accent"
	if strings.HasSuffix(msg, media) {
		return strings.TrimSuffix(msg, media) + "expected one of kind, press, longPress, doubleTap, status, states, refresh, art, artOverlay, hosts, icon, label, sub, tone, accent"
	}
	const kinds = `must be "command", "media" or "atem-fade-to-black"`
	if strings.HasSuffix(msg, kinds) {
		return strings.TrimSuffix(msg, kinds) + `must be "command", "media", "atem-fade-to-black" or "camera"`
	}
	const dial = "expected one of turn, directions, step, press, status, refresh, panel"
	if strings.HasSuffix(msg, dial) {
		return msg + ", headset"
	}
	const state = "expected one of icon, label, sub, tone"
	if strings.HasSuffix(msg, state) {
		return msg + ", accent, blink"
	}
	return msg
}

// patchProto adds the state that the TS lost to the "proto key" case.
func patchProto(v any) any {
	key := v.(*jsonx.Object).Get("keys").([]any)[0].(*jsonx.Object)
	st := jsonx.NewObject()
	f := jsonx.NewObject()
	f.Set("label", "P")
	st.Set("__proto__", f)
	key.Set("states", st)
	return v
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	cases := readGolden(t, "config/load-errors.json").([]any)
	for _, c := range cases {
		o := c.(*jsonx.Object)
		name := o.Get("name").(string)
		want := o.Get("error").(string)
		var path string
		if text, ok := o.Get("json").(string); ok {
			path = filepath.Join(dir, "c.json")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			path = filepath.Join(dir, "missing.json")
		}
		_, err := Load(path)
		// Only the start is the same: the reason is the runtime's own.
		w := strings.ReplaceAll(want, "<dir>", dir)
		start := ""
		for _, kind := range []string{": cannot read: ", ": not JSON: "} {
			if i := strings.Index(w, kind); i >= 0 {
				start = w[:i+len(kind)]
			}
		}
		var ce *Error
		if start == "" || !errors.As(err, &ce) || !strings.HasPrefix(err.Error(), start) {
			t.Errorf("%s: got %v, want the start %q", name, err, start)
		}
		t.Logf("%s: %v", name, err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.json")
	// A byte order mark goes, as with Bun.
	if err := os.WriteFile(path, []byte("\uFEFF{\"brightness\": 5}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.Brightness != 5 {
		t.Fatalf("got %v %v", cfg, err)
	}
	// Bad UTF-8 becomes U+FFFD, as with Bun.
	if err := os.WriteFile(path, []byte("{\"keys\":[{\"label\":\"a\xffb\"}]}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || *cfg.Keys[0].(*CommandKey).Face.Label != "a\uFFFDb" {
		t.Fatalf("got %v %v", cfg, err)
	}
	cfg, err = Load(desk)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KeyArea != (view.KeyArea{Inset: 4, X: -4, Y: -4}) {
		t.Errorf("key area %v", cfg.KeyArea)
	}
}

func TestCalibrate(t *testing.T) {
	cases := readGolden(t, "config/calibrate.json").([]any)
	// The offsets of each case, as scripts/golden.ts gives them.
	offsets := map[string][2]float64{"nan": {0, 0}, "fraction": {0, 0}, "ok": {-3, 0}, "out": {3, 0}}
	for _, c := range cases {
		o := c.(*jsonx.Object)
		name := o.Get("name").(string)
		off := offsets[name]
		a, err := CheckKeyArea(jsfmt.Number(o.Get("value").(string)), off[0], off[1], "calibrate")
		if want, ok := o.Get("error").(string); ok {
			want = withTheme(want)
			if err == nil || err.Error() != want {
				t.Errorf("%s: got %v, want %s", name, err, want)
			}
			continue
		}
		w := o.Get("area").(*jsonx.Object)
		if err != nil || a != (view.KeyArea{Inset: int(w.Get("inset").(float64)), X: int(w.Get("x").(float64)), Y: int(w.Get("y").(float64))}) {
			t.Errorf("%s: got %v %v", name, a, err)
		}
	}
}

// The tests of test/config.test.ts and test/keyarea.test.ts.

func mustParse(t *testing.T, text string) *Config {
	t.Helper()
	cfg, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// desk is Dan's real desk config, the one example of the repository.
var desk = filepath.Join(golden.Dir(), "..", "..", "examples", "desk.json")

func TestDanLayout(t *testing.T) {
	data, err := os.ReadFile(desk)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mustParse(t, string(data))
	if cfg.KeyArea != (view.KeyArea{Inset: 4, X: -4, Y: -4}) {
		t.Errorf("key area %v", cfg.KeyArea)
	}
	if c, ok := cfg.Keys[3].(*CameraKey); !ok || c.Host != "10.0.0.227" || c.Device != "ATEM Mini Pro" || len(c.Power.Status) == 0 {
		t.Errorf("key 3 %#v", cfg.Keys[3])
	}
	if cfg.Keys[7] != nil {
		t.Errorf("key 7 %#v", cfg.Keys[7])
	}
	if k, ok := cfg.Keys[0].(*CommandKey); !ok || !k.Recording || len(k.Needs) != 1 {
		t.Errorf("key 0 %#v", cfg.Keys[0])
	}
	m, ok := cfg.Keys[5].(*MediaKey)
	if !ok || !m.Art || m.ArtOverlay != 0.55 || !m.Status.Media || len(m.Refresh) != 1 || m.Refresh[0].Topic != TopicPlayer {
		t.Errorf("key 5 %#v", cfg.Keys[5])
	}
	if d := cfg.Dials[2].Directions; d != (Directions{"voices", "music"}) {
		t.Errorf("dial 2 directions %v", d)
	}
	if d := cfg.Dials[3]; !d.Status.Media || d.Panel.Kind != panel.NowPlaying {
		t.Errorf("dial 3 %#v", d)
	}
}

func TestDefaults(t *testing.T) {
	cfg := mustParse(t, `{"dials": [{"turn": ["x"]}]}`)
	if cfg.Brightness != 70 || cfg.Keys != [KeyCount]Key{} {
		t.Errorf("got %#v", cfg)
	}
	d := cfg.Dials[0]
	if d.Directions != (Directions{"down", "up"}) || d.Step != 1 || d.Panel.Kind != panel.Blank || cfg.Dials[1] != nil {
		t.Errorf("dial %#v", d)
	}
	if cfg.Sleep != (Sleep{Enabled: true, QuietMs: 250, QuietGapMs: 100, QuietMaxMs: 1000}) {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
}

func TestSleep(t *testing.T) {
	cfg := mustParse(t, `{"sleep": {"enabled": false, "quietMs": 300, "quietGapMs": 0, "quietMaxMs": 300}}`)
	if cfg.Sleep != (Sleep{Enabled: false, QuietMs: 300, QuietGapMs: 0, QuietMaxMs: 300}) {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
	// A field that is not there keeps its default.
	cfg = mustParse(t, `{"sleep": {"quietGapMs": 50}}`)
	if cfg.Sleep != (Sleep{Enabled: true, QuietMs: 250, QuietGapMs: 50, QuietMaxMs: 1000}) {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
	// The overrides of the configuration mode keep the sleep.
	if l := cfg.WithLook(cfg.Look()); l.Sleep != cfg.Sleep {
		t.Errorf("WithLook lost the sleep: %+v", l.Sleep)
	}
}

func TestStatesBlink(t *testing.T) {
	cfg := mustParse(t, `{"keys": [
		{"status": ["s"], "states": {"a": {"tone": "alert", "blink": true}, "b": {"blink": false}, "c": {}}},
		{"kind": "atem-fade-to-black", "host": "h", "states": {"black": {"blink": true}}},
		{"kind": "media", "states": {"paused": {"blink": true}}}]}`)
	k := cfg.Keys[0].(*CommandKey)
	for _, c := range []struct {
		state string
		want  bool
	}{{"a", true}, {"b", false}, {"c", false}} {
		if f, _ := k.States.Lookup(c.state); f.Blink != c.want {
			t.Errorf("%s: blink %v", c.state, f.Blink)
		}
	}
	if f, _ := cfg.Keys[1].(*AtemKey).States.Lookup("black"); !f.Blink {
		t.Error("atem black does not blink")
	}
	if f, _ := cfg.Keys[2].(*MediaKey).States.Lookup("paused"); !f.Blink {
		t.Error("media paused does not blink")
	}
}

func TestRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"pres": ["a"]}]}`, "config.keys[0].pres: unknown field"},
		{`{"keys": [null,null,null,null,null,null,null,null,null]}`, "config.keys: has 9 entries"},
		{`{"keys": [{"press": []}]}`, "config.keys[0].press: must be a non-empty list"},
		{`{"keys": [{"icon": "rocket"}]}`, `config.keys[0].icon: unknown icon "rocket"`},
		{`{"keys": [{"status": ["s"], "states": {"a": {"tone": "blue"}}}]}`, `config.keys[0].states.a.tone: unknown tone "blue"`},
		{`{"keys": [{"states": {"a": {}}}]}`, "config.keys[0].states: needs a status command"},
		{`{"keys": [{"status": ["s"], "states": {"a": {"blink": 1}}}]}`, "config.keys[0].states.a.blink: must be true or false"},
		{`{"keys": [{"blink": true}]}`, "config.keys[0].blink: unknown field"},
		{`{"keys": [{"status": ["s"], "refresh": ["loud"]}]}`, "config.keys[0].refresh[0]: must be"},
		{`{"brightness": 101}`, "config.brightness: must be from 0 to 100"},
		{`{"dials": [{"panel": {"kind": "x"}}]}`, "config.dials[0].panel.kind"},
		{`{"dials": [{"panel": {"kind": "level", "label": "a", "color": "red"}}]}`, "config.dials[0].panel.color"},
		{`{"keys": [{"kind": "atem-fade-to-black"}]}`, "config.keys[0].host: must be a string"},
		{`{"keyArea": {"inset": 3, "offset": {"x": -4}}}`, "config.keyArea.offset.x: -4 moves the face out of the key"},
		{`{"keyArea": {"offset": {"y": 1}}}`, "config.keyArea.offset.y: 1 moves the face out of the key"},
		{`{"keyArea": {"inset": 2.5}}`, "config.keyArea.inset: must be a whole number"},
		{`{"keyArea": {"inset": -1}}`, "config.keyArea.inset: must be from 0 to 40"},
		{`{"keyArea": {"inset": 41}}`, "config.keyArea.inset: must be from 0 to 40"},
		{`{"keyArea": {"margin": 1}}`, "config.keyArea.margin: unknown field"},
		{`{"keys": [{"kind": "media", "artOverlay": 2}]}`, "config.keys[0].artOverlay: must be from 0 to 1"},
		{`{"keys": [{"kind": "media", "art": "yes"}]}`, "config.keys[0].art: must be true or false"},
		{`{"keys": [{"kind": "media", "status": "spotify"}]}`, `must be a command (a list of strings) or "media"`},
		{`{"keys": [`, "config: not JSON: "},
		{`{"sleep": true}`, "config.sleep: must be an object"},
		{`{"sleep": {"quiet": 1}}`, "config.sleep.quiet: unknown field; expected one of enabled, quietMs, quietGapMs, quietMaxMs"},
		{`{"sleep": {"enabled": "no"}}`, "config.sleep.enabled: must be true or false"},
		{`{"sleep": {"quietMs": -1}}`, "config.sleep.quietMs: must be from 0 to 5000"},
		{`{"sleep": {"quietMs": 5001}}`, "config.sleep.quietMs: must be from 0 to 5000"},
		{`{"sleep": {"quietMs": 2.5}}`, "config.sleep.quietMs: must be a whole number of milliseconds"},
		{`{"sleep": {"quietGapMs": 1001}}`, "config.sleep.quietGapMs: must be from 0 to 1000"},
		{`{"sleep": {"quietMaxMs": 10001}}`, "config.sleep.quietMaxMs: must be from 0 to 10000"},
		{`{"sleep": {"quietMaxMs": "1"}}`, "config.sleep.quietMaxMs: must be a number"},
		{`{"sleep": {"quietMs": 600, "quietMaxMs": 500}}`, "config.sleep.quietMaxMs: 500 is shorter than quietMs: it must be from 600 to 10000"},
		{`{"sleep": {"quietMs": 1500}}`, "config.sleep.quietMaxMs: 1000 is shorter than quietMs"},
	} {
		_, err := Parse([]byte(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.text, err, c.want)
		}
	}
}

func TestOrder(t *testing.T) {
	// JavaScript puts array index keys first.
	cfg := mustParse(t, `{"keys": [{"status": ["s"], "states": {"b": {}, "10": {}, "a": {}, "2": {}, "02": {}}}]}`)
	var names []string
	for _, s := range cfg.Keys[0].(*CommandKey).States {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, " "); got != "2 10 b a 02" {
		t.Errorf("order %q", got)
	}
	_, err := Parse([]byte(`{"zzz": 1, "0": 2}`))
	if err == nil || !strings.HasPrefix(err.Error(), "config.0: unknown field") {
		t.Errorf("got %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"keys": [{"status": ["s"], "states": {"a": {"icon": {"d": "M0 0"}}}}], "dials": [{"panel": {"kind": "level", "label": "x"}}]}`))
	f.Add([]byte(`{"keyArea": {"inset": 3, "offset": {"x": -3}}}`))
	f.Add([]byte(`{"theme": {"key": {"labelSize": 20, "labelWeight": 700}, "panel": {"bigSize": 34, "nowPlaying": {"tagSize": 12}}}}`))
	f.Add([]byte(`[1, "\ud800", {"a": -0e-5}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := Parse(data)
		if (cfg == nil) == (err == nil) {
			t.Fatalf("got %v and %v", cfg, err)
		}
	})
}

// toJS gives the config as the TS JSON.stringify wrote it.
func toJS(c *Config) any {
	o := newObj()
	o.Set("brightness", c.Brightness)
	a := newObj()
	a.Set("inset", float64(c.KeyArea.Inset))
	a.Set("x", float64(c.KeyArea.X))
	a.Set("y", float64(c.KeyArea.Y))
	o.Set("keyArea", a)
	keys := []any{}
	for _, k := range c.Keys {
		keys = append(keys, keyJS(k))
	}
	o.Set("keys", keys)
	dials := []any{}
	for _, d := range c.Dials {
		dials = append(dials, dialJS(d))
	}
	o.Set("dials", dials)
	return o
}

func newObj() *jsonx.Object { return jsonx.NewObject() }

func argvJS(a Argv) any {
	out := []any{}
	for _, s := range a {
		out = append(out, s)
	}
	return out
}

func setArgv(o *jsonx.Object, k string, a Argv) {
	if a != nil {
		o.Set(k, argvJS(a))
	}
}

func setStatus(o *jsonx.Object, s Status) {
	if s.Media {
		o.Set("status", "media")
	} else if s.Argv != nil {
		o.Set("status", argvJS(s.Argv))
	}
}

func faceJS(f face.Spec) any {
	o := newObj()
	if f.Icon != nil {
		if f.IconName != "" {
			o.Set("icon", f.IconName)
		} else {
			i := newObj()
			i.Set("d", f.Icon.D)
			i.Set("filled", f.Icon.Filled)
			if f.Icon.Solid != "" {
				i.Set("solid", f.Icon.Solid)
			}
			o.Set("icon", i)
		}
	}
	if f.Label != nil {
		o.Set("label", *f.Label)
	}
	if f.Sub != nil {
		o.Set("sub", *f.Sub)
	}
	if f.Tone != "" {
		o.Set("tone", f.Tone)
	}
	return o
}

func statesJS(s face.States) any {
	o := newObj()
	for _, st := range s {
		o.Set(st.Name, faceJS(st.Face))
	}
	return o
}

func triggersJS(ts []Trigger) any {
	out := []any{}
	for _, t := range ts {
		o := newObj()
		switch {
		case t.Topic != "":
			o.Set("kind", t.Topic)
		case t.Follow != nil:
			o.Set("kind", "follow")
			o.Set("argv", argvJS(t.Follow))
		default:
			o.Set("kind", "interval")
			o.Set("seconds", t.Seconds)
		}
		out = append(out, o)
	}
	return out
}

func hostsJS(h map[string]string) any {
	o := newObj()
	for k, v := range h {
		o.Set(k, v)
	}
	return o
}

func keyJS(k Key) any {
	o := newObj()
	switch k := k.(type) {
	case nil:
		return nil
	case *CommandKey:
		o.Set("kind", "command")
		setArgv(o, "press", k.Press)
		setStatus(o, k.Status)
		o.Set("face", faceJS(k.Face))
		o.Set("states", statesJS(k.States))
		o.Set("refresh", triggersJS(k.Refresh))
	case *MediaKey:
		o.Set("kind", "media")
		setArgv(o, "press", k.Press)
		setStatus(o, k.Status)
		o.Set("face", faceJS(k.Face))
		o.Set("states", statesJS(k.States))
		o.Set("refresh", triggersJS(k.Refresh))
		o.Set("art", k.Art)
		o.Set("artOverlay", k.ArtOverlay)
		o.Set("hosts", hostsJS(k.Hosts))
	case *AtemKey:
		o.Set("kind", "atem-fade-to-black")
		o.Set("host", k.Host)
		o.Set("face", faceJS(k.Face))
		o.Set("states", statesJS(k.States))
	}
	return o
}

func dialJS(d *Dial) any {
	if d == nil {
		return nil
	}
	o := newObj()
	setArgv(o, "turn", d.Turn)
	dir := newObj()
	dir.Set("left", d.Directions.Left)
	dir.Set("right", d.Directions.Right)
	o.Set("directions", dir)
	o.Set("step", d.Step)
	setArgv(o, "press", d.Press)
	setStatus(o, d.Status)
	o.Set("refresh", triggersJS(d.Refresh))
	p := newObj()
	switch d.Panel.Kind {
	case panel.Blank:
		p.Set("kind", "blank")
	case panel.Level:
		p.Set("kind", "level")
		p.Set("label", d.Panel.Label)
		p.Set("badge", d.Panel.Badge)
		if d.Panel.Color != "" {
			p.Set("color", d.Panel.Color)
		}
	case panel.Balance:
		p.Set("kind", "balance")
		p.Set("left", d.Panel.Left)
		p.Set("right", d.Panel.Right)
		if d.Panel.LeftColor != "" {
			p.Set("leftColor", d.Panel.LeftColor)
		}
		if d.Panel.RightColor != "" {
			p.Set("rightColor", d.Panel.RightColor)
		}
	case panel.NowPlaying:
		p.Set("kind", "now-playing")
		p.Set("hosts", hostsJS(d.Panel.Hosts))
	}
	o.Set("panel", p)
	return o
}

// diff compares two decoded values. Key order counts, except in "hosts",
// which is a lookup table. -0 and 0 are equal, as JSON.stringify writes
// both as 0.
func diff(got, want any, path string) string {
	switch w := want.(type) {
	case *jsonx.Object:
		g, ok := got.(*jsonx.Object)
		if !ok {
			return fmt.Sprintf("%s: got %v, want an object", path, got)
		}
		if !strings.HasSuffix(path, ".hosts") && strings.Join(g.Keys(), ",") != strings.Join(w.Keys(), ",") {
			return fmt.Sprintf("%s: keys %v, want %v", path, g.Keys(), w.Keys())
		}
		if len(g.Keys()) != len(w.Keys()) {
			return fmt.Sprintf("%s: keys %v, want %v", path, g.Keys(), w.Keys())
		}
		for _, k := range w.Keys() {
			if d := diff(g.Get(k), w.Get(k), path+"."+k); d != "" {
				return d
			}
		}
		return ""
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Sprintf("%s: got %v, want %v", path, got, w)
		}
		for i := range w {
			if d := diff(g[i], w[i], fmt.Sprintf("%s[%d]", path, i)); d != "" {
				return d
			}
		}
		return ""
	case float64:
		if g, ok := got.(float64); !ok || (g != w && !(math.IsNaN(g) && math.IsNaN(w))) {
			return fmt.Sprintf("%s: got %v, want %v", path, got, w)
		}
		return ""
	}
	if got != want {
		return fmt.Sprintf("%s: got %#v, want %#v", path, got, want)
	}
	return ""
}

func TestHeadset(t *testing.T) {
	const out = `{"status": ["s"], "headset": {"role": "output"}}`
	cfg := mustParse(t, `{"keys": [{"press": ["m"], "headset": {"role": "mic"}}, `+out+`],
		"dials": [{"press": ["m"], "headset": {"role": "mic"}}]}`)
	if o, m := cfg.HeadsetKeys(); o != 1 || m != 0 || !cfg.UsesHeadset() {
		t.Errorf("HeadsetKeys = %d, %d", o, m)
	}
	k := cfg.Keys[1].(*CommandKey)
	if !reflect.DeepEqual(k.Headset, Headset{Role: HeadsetOutput, BatteryLow: 25, BatteryCritical: 12}) {
		t.Errorf("output %+v", k.Headset)
	}
	if cfg.Dials[0].Headset.Role != HeadsetMic {
		t.Errorf("dial %+v", cfg.Dials[0].Headset)
	}
	if k := mustParse(t, `{"keys": [{"status": ["s"], "headset": {"role": "output", "pauseMedia": true}}]}`).Keys[0].(*CommandKey); !k.Headset.PauseMedia {
		t.Error("no pauseMedia")
	}
	cfg = mustParse(t, `{"keys": [{"status": ["s"], "headset": {"role": "output", "batteryLow": 30, "batteryCritical": 30}}]}`)
	if h := cfg.Keys[0].(*CommandKey).Headset; h.BatteryLow != 30 || h.BatteryCritical != 30 {
		t.Errorf("levels %+v", h)
	}
	// A config without a headset object does not use the headset.
	if mustParse(t, `{"keys": [{"press": ["a"]}]}`).UsesHeadset() {
		t.Error("a plain config uses the headset")
	}
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"headset": {"role": "speaker"}}]}`, `config.keys[0].headset.role: must be "output" or "mic"`},
		{`{"keys": [{"headset": {}}]}`, `config.keys[0].headset.role: must be "output" or "mic"`},
		{`{"keys": [{"headset": "mic"}]}`, `config.keys[0].headset: must be an object`},
		{`{"keys": [{"headset": {"role": "output"}}]}`, `config.keys[0].headset: needs a status command`},
		{`{"keys": [{"headset": {"role": "mic", "batteryLow": 5}}]}`, `config.keys[0].headset.batteryLow: is only for the role "output"`},
		{`{"keys": [{"status": ["s"], "headset": {"role": "output", "batteryLow": 10.5}}]}`, `config.keys[0].headset.batteryLow: must be a whole number of percent`},
		{`{"keys": [{"status": ["s"], "headset": {"role": "output", "batteryLow": 101}}]}`, `config.keys[0].headset.batteryLow: must be from 0 to 100`},
		{`{"keys": [{"status": ["s"], "headset": {"role": "output", "batteryCritical": 30}}]}`, `config.keys[0].headset.batteryCritical: 30 is more than batteryLow`},
		{`{"keys": [{"status": ["s"], "headset": {"role": "output", "volume": 1}}]}`, `config.keys[0].headset.volume: unknown field; expected one of role, batteryLow, batteryCritical, pauseMedia, chat, autoSwitch`},
		{`{"keys": [{"headset": {"role": "mic", "pauseMedia": true}}]}`, `config.keys[0].headset.pauseMedia: is only for the role "output"`},
		{`{"keys": [{"status": ["s"], "headset": {"role": "output", "pauseMedia": 1}}]}`, `config.keys[0].headset.pauseMedia: must be true or false`},
		{`{"keys": [` + out + `, ` + out + `]}`, `config.keys[1].headset.role: key 0 already has the role "output"`},
		{`{"keys": [` + out + `, {"headset": {"role": "mic"}}, {"headset": {"role": "mic"}}]}`, `config.keys[2].headset.role: key 1 already has the role "mic"`},
		{`{"keys": [{"headset": {"role": "mic"}}]}`, `config.keys[0].headset.role: "mic" needs a key with the role "output"`},
		{`{"keys": [` + out + `], "dials": [{"headset": {"role": "mic"}}]}`, `config.dials[0].headset.role: "mic" needs a key with the role "mic"`},
		{`{"dials": [{"headset": {"role": "output"}}]}`, `config.dials[0].headset.role: must be "mic" or "mix"`},
		{`{"keys": [{"headset": {"role": "mix"}}]}`, `config.keys[0].headset.role: must be "output" or "mic"`},
		{`{"dials": [{"turn": ["t"], "headset": {"role": "mix"}}]}`, `config.dials[0].headset.role: "mix" needs a balance panel and a turn command`},
		{`{"dials": [{"panel": {"kind": "balance", "left": "L", "right": "R"}, "headset": {"role": "mix"}}]}`, `config.dials[0].headset.role: "mix" needs a balance panel and a turn command`},
		{`{"dials": [{"turn": ["t"], "panel": {"kind": "balance", "left": "L", "right": "R"}, "headset": {"role": "mix", "chat": "up"}}]}`, `config.dials[0].headset.chat: must be "left" or "right"`},
		{`{"dials": [{"headset": {"role": "mic", "chat": "left"}}]}`, `config.dials[0].headset.chat: is only for the role "mix"`},
		{`{"keys": [{"kind": "media", "headset": {"role": "mic"}}]}`, `config.keys[0].headset: unknown field`},
	} {
		_, err := Parse([]byte(c.text))
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want %s...", c.text, err, c.want)
		}
	}
}

func TestRecording(t *testing.T) {
	const mic = `{"status": ["s"], "states": {"live": {"sub": "Live"}, "muted": {"sub": "Muted"}}`
	cfg := mustParse(t, `{"keys": [`+mic+`, "recording": true}, `+mic+`}]}`)
	if k := cfg.Keys[0].(*CommandKey); !k.Recording {
		t.Error("key 0 has no recording")
	}
	if k := cfg.Keys[1].(*CommandKey); k.Recording {
		t.Error("key 1 has recording")
	}
	if !cfg.UsesRecording() {
		t.Error("the config does not use recording")
	}
	if mustParse(t, `{"keys": [`+mic+`}]}`).UsesRecording() {
		t.Error("a plain config uses recording")
	}
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"recording": true}]}`, `config.keys[0].recording: needs a status command and a state "live"`},
		{`{"keys": [{"status": ["s"], "states": {"on": {}}, "recording": true}]}`, `config.keys[0].recording: needs a status command and a state "live"`},
		{`{"keys": [` + mic + `, "recording": "yes"}]}`, `config.keys[0].recording: must be true or false`},
		{`{"keys": [{"kind": "media", "recording": true}]}`, `config.keys[0].recording: unknown field`},
	} {
		_, err := Parse([]byte(c.text))
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want %s...", c.text, err, c.want)
		}
	}
}

func TestNeeds(t *testing.T) {
	const raw = "alsa_input.usb-Focusrite_Vocaster-00.pro-input-0"
	cfg := mustParse(t, `{"keys": [{"status": ["s"], "needs": {"vocaster_hostmic": "`+raw+`"}}, {"press": ["p"]}]}`)
	if k := cfg.Keys[0].(*CommandKey); !reflect.DeepEqual(k.Needs, map[string]string{"vocaster_hostmic": raw}) {
		t.Errorf("needs %v", k.Needs)
	}
	if k := cfg.Keys[1].(*CommandKey); k.Needs != nil {
		t.Errorf("key 1 needs %v", k.Needs)
	}
	if !cfg.UsesNeeds() {
		t.Error("the config does not use needs")
	}
	if mustParse(t, `{"keys": [{"press": ["p"]}]}`).UsesNeeds() {
		t.Error("a plain config uses needs")
	}
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"needs": ["raw"]}]}`, `config.keys[0].needs: must be an object from the name of a default input`},
		{`{"keys": [{"needs": {"mic": 1}}]}`, `config.keys[0].needs.mic: must be a string`},
		{`{"keys": [{"needs": {"mic": ""}}]}`, `config.keys[0].needs.mic: must be the name of an input`},
		{`{"keys": [{"needs": {"": "raw"}}]}`, `config.keys[0].needs: has an empty input name`},
		{`{"keys": [{"kind": "media", "needs": {"mic": "raw"}}]}`, `config.keys[0].needs: unknown field`},
	} {
		_, err := Parse([]byte(c.text))
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want %s...", c.text, err, c.want)
		}
	}
}

func TestAutoSwitch(t *testing.T) {
	const out = `{"status": ["s"], "headset": {"role": "output", "autoSwitch": %s}}`
	parse := func(a string) *CommandKey {
		return mustParse(t, `{"keys": [`+strings.Replace(out, "%s", a, 1)+`]}`).Keys[0].(*CommandKey)
	}
	k := parse(`{"on": ["audio-switch", "Headset"], "off": ["audio-switch", "Speakers"]}`)
	if want := (AutoSwitch{On: Argv{"audio-switch", "Headset"}, Off: Argv{"audio-switch", "Speakers"}}); !reflect.DeepEqual(k.Headset.AutoSwitch, want) {
		t.Errorf("autoSwitch %+v", k.Headset.AutoSwitch)
	}
	if k := parse(`{"off": ["audio-switch", "Speakers"]}`); k.Headset.AutoSwitch.On != nil || k.Headset.AutoSwitch.Off == nil {
		t.Errorf("only off: %+v", k.Headset.AutoSwitch)
	}
	for _, c := range []struct{ text, want string }{
		{strings.Replace(out, "%s", `{}`, 1), `config.keys[0].headset.autoSwitch: needs "on", "off" or both`},
		{strings.Replace(out, "%s", `["a"]`, 1), `config.keys[0].headset.autoSwitch: must be an object`},
		{strings.Replace(out, "%s", `{"on": []}`, 1), `config.keys[0].headset.autoSwitch.on: must be a non-empty list of strings`},
		{strings.Replace(out, "%s", `{"up": ["a"]}`, 1), `config.keys[0].headset.autoSwitch.up: unknown field; expected one of on, off`},
		{`{"headset": {"role": "mic", "autoSwitch": {"on": ["a"]}}}`, `config.keys[0].headset.autoSwitch: is only for the role "output"`},
	} {
		_, err := Parse([]byte(`{"keys": [` + c.text + `]}`))
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want %s...", c.text, err, c.want)
		}
	}
}

func TestMixDial(t *testing.T) {
	const mix = `{"turn": ["mix", "{direction}", "{step}"], "panel": {"kind": "balance", "left": "L", "right": "R"}, "headset": {"role": "mix"%s}}`
	cfg := mustParse(t, `{"dials": [`+strings.Replace(mix, "%s", "", 1)+`]}`)
	if h := cfg.Dials[0].Headset; h.Role != HeadsetMix || h.ChatRight {
		t.Errorf("the mix dial: %+v", h)
	}
	if !cfg.UsesChatMix() || !cfg.UsesHeadset() {
		t.Error("a mix dial alone does not use the headset")
	}
	cfg = mustParse(t, `{"dials": [`+strings.Replace(mix, "%s", `, "chat": "right"`, 1)+`]}`)
	if !cfg.Dials[0].Headset.ChatRight {
		t.Error("chat right is left")
	}
	if mustParse(t, `{"dials": [{"panel": {"kind": "balance", "left": "L", "right": "R"}}]}`).UsesChatMix() {
		t.Error("a plain balance dial uses ChatMix")
	}
}
