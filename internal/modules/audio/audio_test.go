package audio

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

const raw = "alsa_input.usb-Focusrite_Vocaster-00.pro-input-0"

// fakeServer is a sound server that the test drives. A tell reaches the
// module at once, on the test's goroutine.
type fakeServer struct {
	mu      sync.Mutex
	changed func()
	rec     func(Recording)
	inputs  func(Inputs)
	started []string
	mutes   []bool
	err     error
}

func (f *fakeServer) Changes(_ context.Context, changed func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed = changed
	f.started = append(f.started, "changes")
}

func (f *fakeServer) Recording(_ context.Context, tell func(Recording)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rec = tell
	f.started = append(f.started, "recording")
}

func (f *fakeServer) Inputs(_ context.Context, tell func(Inputs)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = tell
	f.started = append(f.started, "inputs")
}

func (f *fakeServer) SetInputMute(_ context.Context, muted bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mutes = append(f.mutes, muted)
	return f.err
}

func (f *fakeServer) watches() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.started...)
}

func parse(t *testing.T, text string) (*config.Config, error) {
	t.Helper()
	mods, err := module.NewRegistry(New(Options{}))
	if err != nil {
		t.Fatal(err)
	}
	return config.Parse([]byte(text), mods)
}

const keys = `"keys": [{"id": "mic", "status": ["s"]}, {"id": "other", "status": ["o"]}]`

// power is the power of a camera key.
const power = `"power": {"on": ["a"], "off": ["b"], "status": ["c"]}`

// The section names keys by id. Its errors tell where the mistake is,
// and the old key fields tell where they went.
func TestSection(t *testing.T) {
	cfg, err := parse(t, `{"version": 2, `+keys+`, "audio": {"recording": ["mic"], "needs": {"other": {"vmic": "`+raw+`", "b": "c"}, "mic": {"vmic": "x"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Sections["audio"].(Section)
	want := Section{Slots: []Slot{
		{ID: "mic", Recording: true, Needs: []Need{{"vmic", "x"}}},
		{ID: "other", Needs: []Need{{"vmic", raw}, {"b", "c"}}},
	}}
	if len(got.Slots) != len(want.Slots) {
		t.Fatalf("slots %+v", got.Slots)
	}
	for i, s := range want.Slots {
		g := got.Slots[i]
		if g.ID != s.ID || g.Recording != s.Recording || !slices.Equal(g.Needs, s.Needs) {
			t.Errorf("slot %d: %+v, want %+v", i, g, s)
		}
	}
	for text, want := range map[string]string{
		`{"version": 2, "audio": {"x": 1}}`:                                    "config.audio.x: unknown field; expected one of recording, needs",
		`{"version": 2, "audio": []}`:                                          "config.audio: must be an object",
		`{"version": 2, "audio": {"recording": "mic"}}`:                        `config.audio.recording: must be a list of key ids, such as ["mic"]`,
		`{"version": 2, "audio": {"recording": ["mic"]}}`:                      `config.audio.recording[0]: "mic" is not the id of a key`,
		`{"version": 2, ` + keys + `, "audio": {"recording": [1]}}`:            `config.audio.recording[0]: must be a string`,
		`{"version": 2, ` + keys + `, "audio": {"recording": ["mic", "mic"]}}`: `config.audio.recording[1]: "mic" is in the list more than once`,
		`{"version": 2, ` + keys + `, "audio": {"needs": ["raw"]}}`:            `config.audio.needs: must be an object from a key id to its needs`,
		`{"version": 2, ` + keys + `, "audio": {"needs": {"x": {}}}}`:          `config.audio.needs.x: "x" is not the id of a key`,
		// A dial and a key of a kind draw no overlays.
		`{"version": 2, "dials": [{"id": "lvl", "status": ["s"]}], "audio": {"recording": ["lvl"]}}`:                             `config.audio.recording[0]: "lvl" is not the id of a key`,
		`{"version": 2, "dials": [{"id": "lvl", "status": ["s"]}], "audio": {"needs": {"lvl": {"m": "r"}}}}`:                     `config.audio.needs.lvl: "lvl" is not the id of a key`,
		`{"version": 2, "keys": [{"id": "cam", "kind": "camera", "host": "h", ` + power + `}], "audio": {"recording": ["cam"]}}`: `config.audio.recording[0]: "cam" is not the id of a key`,
		`{"version": 2, ` + keys + `, "audio": {"needs": {"mic": ["raw"]}}}`:                                                     `config.audio.needs.mic: must be an object from the name of a default input`,
		`{"version": 2, ` + keys + `, "audio": {"needs": {"mic": {"m": 1}}}}`:                                                    `config.audio.needs.mic.m: must be a string`,
		`{"version": 2, ` + keys + `, "audio": {"needs": {"mic": {"m": ""}}}}`:                                                   `config.audio.needs.mic.m: must be the name of an input`,
		`{"version": 2, ` + keys + `, "audio": {"needs": {"mic": {"": "r"}}}}`:                                                   `config.audio.needs.mic: has an empty input name`,
		`{"version": 2, "keys": [{"status": ["s"], "recording": true}]}`:                                                         `config.keys[0].recording: moved; use "recording": [<the key's id>] in the "audio" section`,
		`{"version": 2, "keys": [{"status": ["s"], "needs": {"vmic": "raw"}}]}`:                                                  `config.keys[0].needs: moved; use "needs": {<the key's id>: {...}} in the "audio" section`,
	} {
		_, err := parse(t, text)
		if err == nil || len(err.Error()) < len(want) || err.Error()[:len(want)] != want {
			t.Errorf("%s:\n got  %v\n want %s...", text, err, want)
		}
	}
}

// mount mounts the module with a section on a fake host.
func mount(t *testing.T, f *fakeServer, sec Section) *modtest.Host {
	t.Helper()
	h := modtest.New(t0)
	t.Cleanup(h.Close)
	var srv Server
	if f != nil {
		srv = f
	}
	h.Mount(New(Options{Server: srv}), sec)
	return h
}

// watch follows a source on the loop and gives the states that it got.
func watch(h *modtest.Host, ref core.SourceRef) func() []state.State {
	var mu sync.Mutex
	var got []state.State
	h.OnLoop(func() {
		h.Watch(ref, func(s state.State) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, s)
		})
	})
	return func() []state.State {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
}

func tell[T any](h *modtest.Host, f *fakeServer, pick func(*fakeServer) func(T), v T) {
	f.mu.Lock()
	fn := pick(f)
	f.mu.Unlock()
	fn(v)
	h.Settle()
}

func rec(f *fakeServer) func(Recording) { return f.rec }
func ins(f *fakeServer) func(Inputs)    { return f.inputs }

// The recording source has no state until the driver tells one, and
// emits only a change.
func TestRecordingSource(t *testing.T) {
	f := &fakeServer{}
	h := mount(t, f, Section{})
	if w := f.watches(); !slices.Equal(w, []string{"changes"}) {
		t.Errorf("watches at the mount: %v", w)
	}
	got := watch(h, recordingRef)
	if w := f.watches(); !slices.Equal(w, []string{"changes", "recording"}) {
		t.Errorf("watches after the open: %v", w)
	}
	// The first state is "nothing records": no change, so no emit.
	tell(h, f, rec, Recording{})
	if g := got(); len(g) != 0 {
		t.Errorf("first state: %v", g)
	}
	tell(h, f, rec, Recording{On: true, App: "Firefox"})
	tell(h, f, rec, Recording{On: true, App: "Firefox"})
	tell(h, f, rec, Recording{On: true})
	tell(h, f, rec, Recording{})
	want := []state.State{state.New("on", "app", "Firefox"), state.New("on"), state.New("off")}
	if g := got(); !slices.EqualFunc(g, want, state.State.Equal) {
		t.Errorf("states %v, want %v", g, want)
	}
	// A refresh emits what the module knows.
	h.OnLoop(func() { h.RefreshSource(recordingRef, nil) })
	if g := got(); len(g) != 1 || g[0].Name != "off" {
		t.Errorf("refresh: %v", g)
	}
}

// The needs source emits at each change of the inputs, also when its
// own state stays: the keys draw as often as before.
func TestNeedsSource(t *testing.T) {
	f := &fakeServer{}
	h := mount(t, f, Section{})
	ref := NeedsRef([]Need{{"vmic", raw}})
	got := watch(h, ref)
	tell(h, f, ins, Inputs{})
	tell(h, f, ins, Inputs{Known: true, Default: "vmic", Names: []string{"vmic", raw}})
	tell(h, f, ins, Inputs{Known: true, Default: "vmic", Names: []string{"vmic", raw}})
	tell(h, f, ins, Inputs{Known: true, Default: "vmic", Names: []string{"vmic", raw, "monitor"}})
	tell(h, f, ins, Inputs{Known: true, Default: "vmic", Names: []string{"vmic"}})
	tell(h, f, ins, Inputs{Known: true, Default: "headset", Names: []string{"vmic", "headset"}})
	tell(h, f, ins, Inputs{})
	want := []state.State{state.New("ok"), state.New("ok"), state.New("missing", "input", raw), state.New("ok"), {}}
	if g := got(); !slices.EqualFunc(g, want, state.State.Equal) {
		t.Errorf("states %v, want %v", g, want)
	}
	if w := f.watches(); !slices.Equal(w, []string{"changes", "inputs"}) {
		t.Errorf("watches %v", w)
	}
}

// The audio topic fires at each event of the driver.
func TestTopic(t *testing.T) {
	f := &fakeServer{}
	h := mount(t, f, Section{})
	f.mu.Lock()
	changed := f.changed
	f.mu.Unlock()
	changed()
	changed()
	h.Settle()
	var fires []string
	h.OnLoop(func() { fires = h.Fires() })
	if !slices.Equal(fires, []string{Topic, Topic}) {
		t.Errorf("fires %v", fires)
	}
}

func TestMuteActions(t *testing.T) {
	f := &fakeServer{}
	h := mount(t, f, Section{})
	if r := h.Run(core.ActionRef{Name: MuteInput}); r.Failed() || r.Name != MuteInput {
		t.Errorf("mute: %+v", r)
	}
	if r := h.Run(core.ActionRef{Name: UnmuteInput}); r.Failed() || r.Name != UnmuteInput {
		t.Errorf("unmute: %+v", r)
	}
	f.err = errors.New("no server")
	if r := h.Run(core.ActionRef{Name: MuteInput}); r.Code != 1 || r.Stderr != "no server" {
		t.Errorf("a failed mute: %+v", r)
	}
	if !slices.Equal(f.mutes, []bool{true, false, true}) {
		t.Errorf("mutes %v", f.mutes)
	}
}

// Without a sound server there is nothing to mute: the module does not
// give the mute actions, so a config cannot name them, and the headset
// logic logs that once.
func TestNoServerHasNoMuteActions(t *testing.T) {
	p := New(Options{}).Provides()
	if len(p.Actions) != 0 || !slices.Equal(p.Sources, []string{RecordingSource, NeedsSource}) {
		t.Errorf("provides %+v", p)
	}
	if p := New(Options{Server: &fakeServer{}}).Provides(); !slices.Equal(p.Actions, []string{MuteInput, UnmuteInput}) {
		t.Errorf("with a server: %+v", p)
	}
}

// overlay gives the face that the module's overlay of a slot gives over
// f, for a slot state that selects the configured state of its name.
func overlay(h *modtest.Host, slot string, f view.Face, s state.State) view.Face {
	return overlaySel(h, slot, f, s, s.Name)
}

// overlaySel is overlay with the configured state that the face uses.
func overlaySel(h *modtest.Host, slot string, f view.Face, s state.State, selected string) view.Face {
	h.OnLoop(func() {
		for _, o := range h.Overlays(slot) {
			f = o.Key(f, module.Ctx{Slot: slot, State: s, Selected: selected, Get: h.Get})
		}
	})
	return f
}

// The overlay of a key: NO MIC while its input is missing, over a
// program that records; the program while the key is live.
func TestOverlay(t *testing.T) {
	f := &fakeServer{}
	h := mount(t, f, Section{Slots: []Slot{{ID: "mic", Recording: true, Needs: []Need{{"vmic", raw}}}}})
	var follows []core.SourceRef
	h.OnLoop(func() { follows = h.Overlays("mic")[0].Follows })
	if len(follows) != 2 || follows[0].Key() != NeedsRef([]Need{{"vmic", raw}}).Key() || follows[1].Key() != recordingRef.Key() {
		t.Errorf("follows %v", follows)
	}
	// The engine opens what the overlay follows.
	for _, ref := range follows {
		watch(h, ref)
	}
	base := view.Face{Label: "Mic", Sub: "Live", Tone: "live", Blink: true}
	live, muted := state.New("live"), state.New("muted")
	// Nothing known yet: READY while live, the face while muted.
	if g := overlay(h, "mic", base, live); g.Tone != "idle" || g.Sub != "Ready" {
		t.Errorf("not known: %+v", g)
	}
	if g := overlay(h, "mic", base, muted); g != base {
		t.Errorf("muted: %+v", g)
	}
	// The configured state that the face uses decides, not the state's
	// name: a key with no "live" state shows its "default" for "live".
	if g := overlaySel(h, "mic", base, live, "default"); g != base {
		t.Errorf("live, selects default: %+v", g)
	}
	tell(h, f, rec, Recording{On: true, App: "Firefox"})
	if g := overlay(h, "mic", base, live); g.Tone != "active" || g.Sub != "Firefox" || g.SubFallback != "Live" {
		t.Errorf("Firefox records: %+v", g)
	}
	tell(h, f, ins, Inputs{Known: true, Default: "vmic", Names: []string{"vmic"}})
	for _, s := range []state.State{live, muted} {
		if g := overlay(h, "mic", base, s); g.Tone != "dim" || g.Sub != "No mic" || g.Blink || g.Icon == nil || g.Label != "Mic" {
			t.Errorf("missing, %s: %+v", s.Name, g)
		}
	}
	if logs := h.Logs(); !slices.Equal(logs, []string{"mic: the input " + raw + " is not there; the key shows NO MIC"}) {
		t.Errorf("logs %q", logs)
	}
	tell(h, f, ins, Inputs{Known: true, Default: "vmic", Names: []string{"vmic", raw}})
	if g := overlay(h, "mic", base, live); g.Sub != "Firefox" {
		t.Errorf("back: %+v", g)
	}
	if logs := h.Logs(); !slices.Equal(logs, []string{"mic: no input is missing; the key shows its status"}) {
		t.Errorf("logs %q", logs)
	}
	if g := overlay(h, "other", base, live); g != base {
		t.Errorf("a key that the section does not name: %+v", g)
	}
}

func TestRecordingFace(t *testing.T) {
	base := view.Face{Label: "Mic", Sub: "Live", Tone: "live"}
	for _, c := range []struct {
		rec       Recording
		tone, sub string
		fallback  string
	}{
		{Recording{On: true, App: "Firefox"}, "active", "Firefox", "Live"},
		{Recording{On: true}, "active", "Live", ""},
		{Recording{}, "idle", "Ready", ""},
	} {
		f := RecordingFace(base, RecordingState(c.rec))
		if f.Tone != c.tone || f.Sub != c.sub || f.SubFallback != c.fallback || f.Label != "Mic" {
			t.Errorf("%+v: %+v", c.rec, f)
		}
	}
}

// The sample faces of `tally render`, in the order of the old files.
func TestSampleFaces(t *testing.T) {
	m := New(Options{}).(module.FaceSampler)
	sec := Section{Slots: []Slot{{ID: "mic", Recording: true, Needs: []Need{{"vmic", raw}}}, {ID: "rec", Recording: true}}}
	face := func(s state.State) view.Face { return view.Face{Label: "Mic", Sub: s.Name} }
	var names []string
	for _, s := range m.SampleFaces(sec, "mic", face) {
		names = append(names, s.Name)
	}
	want := []string{"recording-firefox", "recording-no-name", "recording-too-wide", "recording-ready", "needs-missing"}
	if !slices.Equal(names, want) {
		t.Errorf("samples %v, want %v", names, want)
	}
	if s := m.SampleFaces(sec, "rec", face); len(s) != 4 {
		t.Errorf("recording only: %v", s)
	}
	if s := m.SampleFaces(sec, "x", face); len(s) != 0 {
		t.Errorf("another key: %v", s)
	}
}
