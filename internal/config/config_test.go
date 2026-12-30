package config

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/display"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/panel"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/view"
)

// testMods are the modules of the tests: the command, audio and media
// modules, as the daemon wires them.
func testMods() *module.Registry {
	mods, err := module.NewRegistry(command.New(command.Options{}), audio.New(audio.Options{}), media.New(media.Options{}),
		atem.New(atem.Options{}), camera.New(camera.Options{}))
	if err != nil {
		panic(err)
	}
	return mods
}

// deskMods are testMods with the headset and display modules, for Dan's
// desk: its sleep follows the display, and it has a "headset" section.
// The golden cases keep testMods, so their lists of topics and sections
// stay the same.
func deskMods() *module.Registry {
	mods, err := module.NewRegistry(append(testMods().Modules(), headset.New(headset.Options{}), display.New(display.Options{}))...)
	if err != nil {
		panic(err)
	}
	return mods
}

var emptyObject = regexp.MustCompile(`^\s*\{\s*\}`)

// v2 puts "version": 2 first in the object of a config text. Text that
// is not an object stays as it is.
func v2(text string) string {
	t := strings.TrimLeft(text, " \t\r\n")
	switch {
	case strings.HasPrefix(strings.Join(strings.Fields(t), ""), `{"version":`):
		return text
	case emptyObject.MatchString(t):
		return emptyObject.ReplaceAllString(t, `{"version":2}`)
	case strings.HasPrefix(t, "{"):
		return `{"version":2,` + t[1:]
	}
	return text
}

// parseText checks a config text with the test modules, as v2 gives it.
func parseText(text string) (*Config, error) { return Parse([]byte(v2(text)), testMods()) }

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

var update = flag.Bool("update", false, "write config/cases.json.gz again from this tally")

// TestGoldenCases checks each config case: its error message, or the
// config that it gives. The TypeScript tally recorded the cases. Schema
// v2 changed them on purpose: -update writes them again from this
// tally, each case's text with "version": 2. Review the diff.
func TestGoldenCases(t *testing.T) {
	cases := readGolden(t, "config/cases.json").([]any)
	if len(cases) < 4000 {
		t.Fatalf("only %d cases", len(cases))
	}
	if *update {
		writeCases(t, cases)
		return
	}
	var bad int
	for _, c := range cases {
		o := c.(*jsonx.Object)
		name := o.Get("name").(string)
		text := o.Get("json").(string)
		cfg, err := Parse([]byte(text), testMods())
		if want, ok := o.Get("error").(string); ok {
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
		if d := diff(toJS(cfg), o.Get("parsed"), "parsed"); d != "" {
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

// writeCases writes the cases again: the text as v2 gives it, and the
// error or the config of this tally.
func writeCases(t *testing.T, cases []any) {
	if err := os.WriteFile(golden.Path("config/cases.json.gz"), caseFile(cases), 0o644); err != nil {
		t.Fatal(err)
	}
}

// caseFile gives the gzipped file of the cases, written again from
// this tally. The same cases give the same bytes.
func caseFile(cases []any) []byte {
	var out []any
	for _, c := range cases {
		o := c.(*jsonx.Object)
		n := jsonx.NewObject()
		n.Set("name", o.Get("name"))
		text := o.Get("json").(string)
		if !strings.HasPrefix(strings.TrimSpace(text), `{"version":`) {
			text = v2(text)
		}
		n.Set("json", text)
		if cfg, err := Parse([]byte(text), testMods()); err != nil {
			n.Set("error", err.Error())
		} else {
			n.Set("parsed", toJS(cfg))
		}
		out = append(out, n)
	}
	var b bytes.Buffer
	encode(&b, out, "")
	b.WriteString("\n")
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(b.Bytes())
	w.Close()
	return z.Bytes()
}

// -update writes the same file each time: no map order gets into it.
func TestCaseFileIsStable(t *testing.T) {
	cases := readGolden(t, "config/cases.json").([]any)
	first, second := caseFile(cases), caseFile(cases)
	if !bytes.Equal(first, second) {
		t.Error("two writes of the cases differ")
	}
}

// encode writes a decoded value as indented JSON, in key order.
func encode(b *bytes.Buffer, v any, indent string) {
	in := indent + " "
	switch v := v.(type) {
	case *jsonx.Object:
		if v.Len() == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range v.Keys() {
			b.WriteString(in)
			encode(b, k, in)
			b.WriteString(": ")
			encode(b, v.Get(k), in)
			if i < v.Len()-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "}")
	case []any:
		if len(v) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range v {
			b.WriteString(in)
			encode(b, e, in)
			if i < len(v)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "]")
	case float64:
		b.WriteString(jsfmt.String(v))
	default:
		var s bytes.Buffer
		e := json.NewEncoder(&s)
		e.SetEscapeHTML(false)
		if err := e.Encode(v); err != nil {
			panic(err)
		}
		b.Write(bytes.TrimRight(s.Bytes(), "\n"))
	}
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
		_, err := Load(path, testMods())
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
	if err := os.WriteFile(path, []byte("\uFEFF{\"version\": 2, \"brightness\": 5}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, testMods())
	if err != nil || cfg.Brightness != 5 {
		t.Fatalf("got %v %v", cfg, err)
	}
	// Bad UTF-8 becomes U+FFFD, as with Bun.
	if err := os.WriteFile(path, []byte("{\"version\": 2, \"keys\":[{\"label\":\"a\xffb\"}]}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path, testMods())
	if err != nil || *cfg.Keys[0].(*CommandKey).Face.Label != "a\uFFFDb" {
		t.Fatalf("got %v %v", cfg, err)
	}
	cfg, err = Load(desk, deskMods())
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
	cfg, err := parseText((text))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// desk is Dan's real desk config, the one example of the repository.
var desk = filepath.Join(golden.Dir(), "..", "..", "examples", "desk.json")

// The camera has the state and the word of each source that is on. Its amber is
// a choice of the config: it reminds a person to switch the camera off.
func TestTheCameraIsReadyInAmber(t *testing.T) {
	data, err := os.ReadFile(desk)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data, deskMods())
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[3].(*CommandKey)
	if st, _ := k.States.Lookup(face.ReadyState); st.Sub != nil || st.Tone != "on" {
		t.Errorf("the entry %+v", st)
	}
	if f := face.Select(k.Face, k.States, state.New(face.ReadyState)); f.Sub != view.ReadyWord || f.Tone != "on" {
		t.Errorf("the face %+v", f)
	}
}

func TestDanLayout(t *testing.T) {
	data, err := os.ReadFile(desk)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data, deskMods())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KeyArea != (view.KeyArea{Inset: 4, X: -4, Y: -4}) {
		t.Errorf("key area %v", cfg.KeyArea)
	}
	if cfg.Sleep.Source.Name != "display" || cfg.Sleep.State != "off" {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
	if c, ok := cfg.Keys[3].(*CommandKey); !ok || c.ID != "camera" || c.Status.Name != "camera" || c.LongPress == nil {
		t.Errorf("key 3 %#v", cfg.Keys[3])
	}
	cam, _ := cfg.Sections["camera"].(camera.Config)
	if len(cam.Entries) != 1 || cam.Entries[0].Slot != "camera" || cam.Entries[0].Device != "ATEM Mini Pro" || len(cam.Entries[0].Status) == 0 {
		t.Errorf("camera section %#v", cfg.Sections["camera"])
	}
	if a, _ := cfg.Sections["atem"].(atem.Config); len(a.Switchers) != 1 || a.Switchers[0].Host != "10.0.0.227" {
		t.Errorf("atem section %#v", cfg.Sections["atem"])
	}
	if cfg.Keys[7] != nil {
		t.Errorf("key 7 %#v", cfg.Keys[7])
	}
	if a, ok := cfg.Sections["audio"].(audio.Section); !ok || len(a.Slots) != 1 || a.Slots[0].ID != "mic" || !a.Slots[0].Recording || len(a.Slots[0].Needs) != 1 {
		t.Errorf("audio %#v", cfg.Sections["audio"])
	}
	m, ok := cfg.Keys[5].(*CommandKey)
	if !ok || m.Face.Image != "{art}" || m.Face.ImageOverlay != 0.55 || m.Status.Name != "media" || len(m.Refresh) != 1 || m.Refresh[0].Topic != "media" {
		t.Errorf("key 5 %#v", cfg.Keys[5])
	}
	if cfg.KeySlot(5) != "media" || cfg.DialSlot(3) != "seek" || cfg.KeySlot(7) != "key 7" {
		t.Errorf("slots %q %q %q", cfg.KeySlot(5), cfg.DialSlot(3), cfg.KeySlot(7))
	}
	if d := cfg.Dials[2].Directions; d != (Directions{"voices", "music"}) {
		t.Errorf("dial 2 directions %v", d)
	}
	if d := cfg.Dials[3]; d.Status.Name != "media" || d.Panel.Kind != panel.NowPlaying {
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
	if cfg.Sleep.IsSet() || cfg.Sleep.State != "" || cfg.Sleep.QuietMs != 250 || cfg.Sleep.QuietGapMs != 100 || cfg.Sleep.QuietMaxMs != 1000 {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
}

// sameSleep tells if two sleeps are the same.
func sameSleep(a, b Sleep) bool {
	return a.Source.Key() == b.Source.Key() && a.State == b.State &&
		a.QuietMs == b.QuietMs && a.QuietGapMs == b.QuietGapMs && a.QuietMaxMs == b.QuietMaxMs
}

// The sleep follows any source by name: the core knows no display.
func TestSleep(t *testing.T) {
	cfg := mustParse(t, `{"sleep": {"source": "media", "state": "none", "quietMs": 300, "quietGapMs": 0, "quietMaxMs": 300}}`)
	want := Sleep{Source: core.SourceRef{Name: "media"}, State: "none", QuietMs: 300, QuietGapMs: 0, QuietMaxMs: 300}
	if !sameSleep(cfg.Sleep, want) || !cfg.Sleep.IsSet() {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
	if !cfg.Names()["media"] {
		t.Errorf("the sleep's source is not a name of the config: %v", cfg.Names())
	}
	// A field that is not there keeps its default. Any status form is a
	// source.
	cfg = mustParse(t, `{"sleep": {"source": ["power", "status"], "state": "off", "quietGapMs": 50}}`)
	want = Sleep{Source: core.SourceRef{Name: "exec", Args: []string{"power", "status"}}, State: "off", QuietMs: 250, QuietGapMs: 50, QuietMaxMs: 1000}
	if !sameSleep(cfg.Sleep, want) {
		t.Errorf("sleep %+v", cfg.Sleep)
	}
	// The overrides of the configuration mode keep the sleep.
	if l := cfg.WithLook(cfg.Look()); !sameSleep(l.Sleep, cfg.Sleep) {
		t.Errorf("WithLook lost the sleep: %+v", l.Sleep)
	}
}

func TestStatesBlink(t *testing.T) {
	cfg := mustParse(t, `{"keys": [
		{"status": ["s"], "states": {"a": {"tone": "alert", "blink": true}, "b": {"blink": false}, "c": {}}},
		{"status": {"source": "atem"}, "states": {"black": {"blink": true}}},
		{"status": {"source": "media"}, "states": {"paused": {"blink": true}}}]}`)
	k := cfg.Keys[0].(*CommandKey)
	for _, c := range []struct {
		state string
		want  bool
	}{{"a", true}, {"b", false}, {"c", false}} {
		if f, _ := k.States.Lookup(c.state); f.Blink != c.want {
			t.Errorf("%s: blink %v", c.state, f.Blink)
		}
	}
	if f, _ := cfg.Keys[1].(*CommandKey).States.Lookup("black"); !f.Blink {
		t.Error("atem black does not blink")
	}
	if f, _ := cfg.Keys[2].(*CommandKey).States.Lookup("paused"); !f.Blink {
		t.Error("media paused does not blink")
	}
}

func TestRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"pres": ["a"]}]}`, "config.keys[0].pres: unknown field"},
		{`{"keys": [null,null,null,null,null,null,null,null,null]}`, "config.keys: has 9 entries"},
		{`{"keys": [{"press": []}]}`, "config.keys[0].press: must be a non-empty list"},
		{`{"keys": [{"icon": "rocket"}]}`, `config.keys[0].icon: unknown icon "rocket"`},
		{`{"keys": [{"status": ["s"], "states": {"a": {"tone": "pending"}}}]}`, `config.keys[0].states.a.tone: the tone "pending" moved; use "running"`},
		{`{"keys": [{"status": ["s"], "states": {"a": {"tone": "blue"}}}]}`, `config.keys[0].states.a.tone: unknown tone "blue"`},
		{`{"keys": [{"states": {"a": {}}}]}`, "config.keys[0].states: needs a status"},
		{`{"keys": [{"status": ["s"], "states": {"a": {"blink": 1}}}]}`, "config.keys[0].states.a.blink: must be true or false"},
		{`{"keys": [{"blink": true}]}`, "config.keys[0].blink: unknown field"},
		{`{"keys": [{"status": ["s"], "refresh": ["loud"]}]}`, "config.keys[0].refresh[0]: must be"},
		{`{"brightness": 101}`, "config.brightness: must be from 0 to 100"},
		{`{"dials": [{"panel": {"kind": "x"}}]}`, "config.dials[0].panel.kind"},
		{`{"dials": [{"panel": {"kind": "level", "label": "a", "color": "red"}}]}`, "config.dials[0].panel.color"},
		{`{"keys": [{"kind": "atem-fade-to-black"}]}`, `config.keys[0].kind: moved; use a key with "status": {"source": "atem"}`},
		{`{"keyArea": {"inset": 3, "offset": {"x": -4}}}`, "config.keyArea.offset.x: -4 moves the face out of the key"},
		{`{"keyArea": {"offset": {"y": 1}}}`, "config.keyArea.offset.y: 1 moves the face out of the key"},
		{`{"keyArea": {"inset": 2.5}}`, "config.keyArea.inset: must be a whole number"},
		{`{"keyArea": {"inset": -1}}`, "config.keyArea.inset: must be from 0 to 40"},
		{`{"keyArea": {"inset": 41}}`, "config.keyArea.inset: must be from 0 to 40"},
		{`{"keyArea": {"margin": 1}}`, "config.keyArea.margin: unknown field"},
		{`{"keys": [{"image": "{art}", "imageOverlay": 2}]}`, "config.keys[0].imageOverlay: must be from 0 to 1"},
		{`{"keys": [{"image": true}]}`, "config.keys[0].image: must be a string"},
		{`{"keys": [{"status": "spotify"}]}`, `config.keys[0].status: must be a command (a list of strings), {"source": name} or {"cmd": [command...]}`},
		{`{"keys": [`, "config: not JSON: "},
		{`{"sleep": true}`, "config.sleep: must be an object"},
		{`{"sleep": {"source": "media", "state": "none", "quiet": 1}}`, "config.sleep.quiet: unknown field; expected one of source, state, quietMs, quietGapMs, quietMaxMs"},
		{`{"sleep": {"enabled": true}}`, `config.sleep.enabled: moved; use "source" and "state": the deck sleeps while that source has that state, such as {"source": "display", "state": "off"}. Leave out "sleep" for no sleep`},
		{`{"sleep": {"enabled": false, "quietMs": 300}}`, "config.sleep.enabled: moved; use "},
		{`{"sleep": {}}`, `config.sleep: needs "source" and "state"`},
		{`{"sleep": {"source": "media"}}`, `config.sleep: needs "source" and "state"`},
		{`{"sleep": {"state": "off"}}`, `config.sleep: needs "source" and "state"`},
		{`{"sleep": {"source": "display", "state": "off"}}`, `config.sleep.source: unknown source "display"; no module of this tally gives it`},
		{`{"sleep": {"source": "exec", "state": "off"}}`, `config.sleep.source: the source "exec" needs "args"`},
		{`{"sleep": {"source": "media", "state": 0}}`, "config.sleep.state: must be a string"},
		{`{"sleep": {"source": "media", "state": "none", "quietMs": -1}}`, "config.sleep.quietMs: must be from 0 to 5000"},
		{`{"sleep": {"source": "media", "state": "none", "quietMs": 5001}}`, "config.sleep.quietMs: must be from 0 to 5000"},
		{`{"sleep": {"source": "media", "state": "none", "quietMs": 2.5}}`, "config.sleep.quietMs: must be a whole number of milliseconds"},
		{`{"sleep": {"source": "media", "state": "none", "quietGapMs": 1001}}`, "config.sleep.quietGapMs: must be from 0 to 1000"},
		{`{"sleep": {"source": "media", "state": "none", "quietMaxMs": 10001}}`, "config.sleep.quietMaxMs: must be from 0 to 10000"},
		{`{"sleep": {"source": "media", "state": "none", "quietMaxMs": "1"}}`, "config.sleep.quietMaxMs: must be a number"},
		{`{"sleep": {"source": "media", "state": "none", "quietMs": 600, "quietMaxMs": 500}}`, "config.sleep.quietMaxMs: 500 is shorter than quietMs: it must be from 600 to 10000"},
		{`{"sleep": {"source": "media", "state": "none", "quietMs": 1500}}`, "config.sleep.quietMaxMs: 1000 is shorter than quietMs"},
	} {
		_, err := parseText((c.text))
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
	_, err := parseText((`{"zzz": 1, "0": 2}`))
	if err == nil || !strings.HasPrefix(err.Error(), "config.0: unknown field") {
		t.Errorf("got %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"version": 2, "keys": [{"id": "a", "press": {"then": [["x"], {"wait": {"delay": "1s"}}]}, "status": {"source": "media"}, "states": {"a": {"icon": {"d": "M0 0"}}}}], "dials": [{"panel": {"kind": "level", "label": "x"}}]}`))
	f.Add([]byte(`{"keyArea": {"inset": 3, "offset": {"x": -3}}}`))
	f.Add([]byte(`{"theme": {"key": {"labelSize": 20, "labelWeight": 700}, "panel": {"bigSize": 34, "nowPlaying": {"tagSize": 12}}}}`))
	f.Add([]byte(`[1, "\ud800", {"a": -0e-5}]`))
	mods := testMods()
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := Parse(data, mods)
		if (cfg == nil) == (err == nil) {
			t.Fatalf("got %v and %v", cfg, err)
		}
	})
}

// toJS gives the config as the TS JSON.stringify wrote it.
func toJS(c *Config) any {
	o := newObj()
	o.Set("version", float64(c.Version))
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
	if h, ok := c.Sections["media"].(map[string]string); ok {
		m := newObj()
		m.Set("hosts", hostsJS(h))
		o.Set("media", m)
	}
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

func setStatus(o *jsonx.Object, s Status) {
	if !s.IsSet() {
		return
	}
	st := newObj()
	st.Set("source", s.Name)
	if s.Args != nil {
		st.Set("args", argvJS(s.Args))
	}
	o.Set("status", st)
}

// actionJS gives an action as a tree: its name, its args, its steps and
// its wait.
func actionJS(a core.ActionRef) any {
	o := newObj()
	o.Set("action", a.Name)
	if a.Args != nil {
		o.Set("args", argvJS(a.Args))
	}
	if a.Steps != nil {
		steps := []any{}
		for _, st := range a.Steps {
			steps = append(steps, actionJS(st))
		}
		o.Set("steps", steps)
	}
	if a.Name == core.WaitFor {
		w := newObj()
		if a.Wait.Source.Name != "" {
			w.Set("source", a.Wait.Source.String())
			w.Set("state", a.Wait.State)
		}
		w.Set("timeoutMs", float64(a.Wait.Timeout.Milliseconds()))
		w.Set("delayMs", float64(a.Wait.Delay.Milliseconds()))
		o.Set("wait", w)
	}
	return o
}

func setAction(o *jsonx.Object, k string, a Action) {
	if a != nil {
		o.Set(k, actionJS(*a))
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

// hostsJS gives the hosts in sorted order, so the case file is stable.
func hostsJS(h map[string]string) any {
	o := newObj()
	for _, k := range slices.Sorted(maps.Keys(h)) {
		o.Set(k, h[k])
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
		if k.ID != "" {
			o.Set("id", k.ID)
		}
		setAction(o, "press", k.Press)
		setAction(o, "longPress", k.LongPress)
		setAction(o, "doubleTap", k.DoubleTap)
		setStatus(o, k.Status)
		o.Set("face", faceJS(k.Face))
		if k.Face.Image != "" {
			o.Set("image", k.Face.Image)
			o.Set("imageOverlay", k.Face.ImageOverlay)
		}
		o.Set("states", statesJS(k.States))
		o.Set("refresh", triggersJS(k.Refresh))
	}
	return o
}

func dialJS(d *Dial) any {
	if d == nil {
		return nil
	}
	o := newObj()
	if d.ID != "" {
		o.Set("id", d.ID)
	}
	setAction(o, "turn", d.Turn)
	dir := newObj()
	dir.Set("left", d.Directions.Left)
	dir.Set("right", d.Directions.Right)
	o.Set("directions", dir)
	o.Set("step", d.Step)
	setAction(o, "press", d.Press)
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

// The old "recording" and "needs" fields of a key moved to the "audio"
// section.
func TestRecordingAndNeedsMoved(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"status": ["s"], "recording": true}]}`, `config.keys[0].recording: moved; use "recording": [<the key's id>] in the "audio" section`},
		{`{"keys": [{"needs": {"mic": "raw"}}]}`, `config.keys[0].needs: moved; use "needs": {<the key's id>: {...}} in the "audio" section`},
		// The section names keys only: a dial draws no key overlays.
		{`{"dials": [{"id": "lvl", "status": ["s"]}], "audio": {"recording": ["lvl"]}}`, `config.audio.recording[0]: "lvl" is not the id of a key`},
	} {
		_, err := parseText(c.text)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want %s...", c.text, err, c.want)
		}
	}
}

// No key or dial has the empty id, also when a key or a dial has no id:
// a section that names "" names no slot.
func TestTheEmptyIDNamesNoSlot(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"label": "A", "status": ["s"]}],
		"dials": [{"turn": ["t", "{direction}"], "panel": {"kind": "balance", "left": "L", "right": "R"}}]}`)
	if hasCommandKey(cfg, "") {
		t.Error("a key has the empty id")
	}
	if _, ok := keyStatus(cfg, ""); ok {
		t.Error("a key with the empty id has a status")
	}
	if dialOf(cfg, "") != nil {
		t.Error("a dial has the empty id")
	}
}
