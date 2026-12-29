package media

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

type vectors struct {
	SiteName []struct {
		URL   string
		Hosts string
		Site  *string
	}
	Hosts map[string]map[string]string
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

func TestSiteName(t *testing.T) {
	v := load(t)
	for _, c := range v.SiteName {
		got, ok := SiteName(c.URL, v.Hosts[c.Hosts])
		if ok != (c.Site != nil) || got != str(c.Site) {
			h, hok := Hostname(c.URL)
			t.Errorf("%q (%s): got %q %v, want %v (host %q %v)", c.URL, c.Hosts, got, ok, str(c.Site), h, hok)
		}
	}
	if d := DefaultHosts(); len(d) != len(v.Hosts["default"]) {
		t.Errorf("default hosts %v", d)
	}
}

func TestHostname(t *testing.T) {
	// From Bun's new URL(...).hostname.
	for _, c := range []struct{ url, host string }{
		{"https://ＹＯＵ。com", "you.com"},
		{"https://faß.de", "xn--fa-hia.de"},
		{"https://bücher.example.org", "xn--bcher-kva.example.org"},
		{"https://0x7f.1/", "127.0.0.1"},
		{"foo://Ex.COM/", "Ex.COM"},
		{"file:///a", ""},
		{"https://a.b:65535/", "a.b"},
	} {
		if got, ok := Hostname(c.url); !ok || got != c.host {
			t.Errorf("%q: got %q %v, want %q", c.url, got, ok, c.host)
		}
	}
	for _, bad := range []string{"https://a.b:65536/", "https://a.b:x/", "https://", "https://a b/", "https://1.2.3.256/"} {
		if got, ok := Hostname(bad); ok {
			t.Errorf("%q: got %q, want a failure", bad, got)
		}
	}
}

// StateOf gives the name and the fields that the README tells.
func TestStateOf(t *testing.T) {
	tr := Track{Status: "Playing", Player: "spotify", URL: "https://open.spotify.com/x", Title: "A", Artist: "C, D",
		Album: "L", Position: 30_000_000, Length: 120_000_000, ArtURL: "https://i/x"}
	want := state.New("playing", "player", "spotify", "url", "https://open.spotify.com/x", "title", "A", "artist", "C, D",
		"album", "L", "art", "https://i/x", "source", "Spotify", "position", "30", "length", "120")
	if got := StateOf(tr, DefaultHosts()); !got.Equal(want) {
		t.Errorf("got %+v", got)
	}
	tr = Track{Status: "Paused", Player: "chromium", Position: -1, Length: -1}
	if got := StateOf(tr, DefaultHosts()); !got.Equal(state.New("paused", "player", "chromium", "source", "chromium")) {
		t.Errorf("unknown times: %+v", got)
	}
	if got := StateOf(Track{Status: "Stopped", Player: "playerctld", Length: 0}, nil); !got.Equal(state.New("stopped", "source", "Media", "position", "0")) {
		t.Errorf("playerctld is no player: %+v", got)
	}
	if got := StateOf(Track{Status: "Loading"}, nil); !got.Equal(state.New("none")) {
		t.Errorf("an unknown status: %+v", got)
	}
}

type fake struct {
	t   Track
	ok  bool
	err error
}

func (f fake) Changes(context.Context) <-chan struct{}  { return nil }
func (f fake) Now(context.Context) (Track, bool, error) { return f.t, f.ok, f.err }

// No player and a driver error give "none" and a failure, for the log.
func TestRead(t *testing.T) {
	if s, r := Read(context.Background(), fake{}, nil); s.Name != "none" || r.Name != "media" || r.Code != 1 || r.Stderr != NoPlayer {
		t.Errorf("no player: %+v %+v", s, r)
	}
	if s, r := Read(context.Background(), fake{err: errors.New("no bus")}, nil); s.Name != "none" || r.Stderr != "no bus" {
		t.Errorf("error: %+v %+v", s, r)
	}
	if s, r := Read(context.Background(), fake{t: Track{Status: "Playing"}, ok: true}, nil); s.Name != "playing" || r.Failed() {
		t.Errorf("playing: %+v %+v", s, r)
	}
}

type player struct {
	status string
	calls  []string
}

func (p *player) Active(context.Context) (string, string, bool, error) {
	return "bus.a", p.status, true, nil
}
func (p *player) Pause(_ context.Context, bus string) error {
	p.calls = append(p.calls, "pause "+bus)
	return nil
}
func (p *player) Play(_ context.Context, bus string) error {
	p.calls = append(p.calls, "play "+bus)
	return nil
}

// pause-playing pauses only a player that plays; resume plays it once.
func TestActions(t *testing.T) {
	h := modtest.New(t0)
	defer h.Close()
	p := &player{status: "Paused"}
	h.Mount(New(Options{Player: p}), nil)
	for _, a := range []string{PausePlaying, Resume} {
		if r := h.Run(core.ActionRef{Name: a}); r.Failed() {
			t.Errorf("%s: %+v", a, r)
		}
	}
	p.status = "Playing"
	for _, a := range []string{PausePlaying, Resume, Resume} {
		h.Run(core.ActionRef{Name: a})
	}
	if len(p.calls) != 2 || p.calls[0] != "pause bus.a" || p.calls[1] != "play bus.a" {
		t.Errorf("calls %v", p.calls)
	}
}

func parse(t *testing.T, text string) (*config.Config, error) {
	t.Helper()
	mods, err := module.NewRegistry(New(Options{}))
	if err != nil {
		t.Fatal(err)
	}
	return config.Parse([]byte(text), mods)
}

// The section gives the hosts over the defaults, and the forms of the
// old media key give "moved; use ..." errors.
func TestSection(t *testing.T) {
	cfg, err := parse(t, `{"version": 2, "media": {"hosts": {"Example.COM": "Ex"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	hosts := cfg.Sections["media"].(map[string]string)
	if hosts["example.com"] != "Ex" || hosts["open.spotify.com"] != "Spotify" {
		t.Errorf("hosts %v", hosts)
	}
	for text, want := range map[string]string{
		`{"version": 2, "media": {"x": 1}}`:                                          "config.media.x: unknown field; expected one of hosts",
		`{"version": 2, "media": []}`:                                                "config.media: must be an object",
		`{"version": 2, "keys": [{"kind": "media"}]}`:                                `config.keys[0].kind: moved; use a key with "status": {"source": "media"}`,
		`{"version": 2, "keys": [{"status": "media"}]}`:                              `config.keys[0].status: moved; use {"source": "media"}`,
		`{"version": 2, "keys": [{"art": true}]}`:                                    `config.keys[0].art: moved; use "image": "{art}"`,
		`{"version": 2, "keys": [{"artOverlay": 1}]}`:                                `config.keys[0].artOverlay: moved; use "imageOverlay"`,
		`{"version": 2, "keys": [{"status": ["s"], "refresh": ["player"]}]}`:         `config.keys[0].refresh[0]: moved; use "media"`,
		`{"version": 2, "dials": [{"panel": {"kind": "now-playing", "hosts": {}}}]}`: `config.dials[0].panel.hosts: moved; use the "hosts" of the "media" section`,
	} {
		_, err := parse(t, text)
		if err == nil || len(err.Error()) < len(want) || err.Error()[:len(want)] != want {
			t.Errorf("%s:\n got  %v\n want %s...", text, err, want)
		}
	}
}

// The media key of the README is a generic key; it shows what the old
// built-in media key showed.
func TestMediaKeyFaces(t *testing.T) {
	cfg, err := parse(t, `{"version": 2, "keys": [{"status": {"source": "media"}, "refresh": ["media"],
		"label": "{source}", "image": "{art}", "states": {
		"playing": {"icon": "pause", "sub": "Playing"}, "paused": {"icon": "play", "sub": "Paused"},
		"stopped": {"icon": "play", "sub": "Stopped"},
		"none": {"icon": "play", "label": "Media", "sub": "No player", "tone": "dim"}}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[0].(*config.CommandKey)
	sel := func(s state.State) view.Face { return face.Select(k.Face, k.States, s) }
	playing := state.New("playing", "source", "Spotify", "art", "https://i/x")
	if f := sel(playing); f.Icon != config.BuiltinIcon("pause") || f.Label != "Spotify" || f.Sub != "Playing" || f.Tone != "idle" {
		t.Errorf("playing: %+v", f)
	}
	if f := sel(state.New("paused", "source", "YouTube")); f.Icon != config.BuiltinIcon("play") || f.Label != "YouTube" || f.Sub != "Paused" {
		t.Errorf("paused: %+v", f)
	}
	if f := sel(state.New("none")); f.Icon != config.BuiltinIcon("play") || f.Label != "Media" || f.Sub != "No player" || f.Tone != "dim" {
		t.Errorf("none: %+v", f)
	}
	if face.Image(k.Face, playing) != "https://i/x" || face.Image(k.Face, state.New("none")) != "" || k.Face.ImageOverlay != 0.55 {
		t.Error("the image is the cover, and none has none")
	}
}
