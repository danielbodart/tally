package media

import (
	"context"
	"errors"
	"slices"
	"sync"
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

// The module reads its source once for `tally render --live`, with the
// hosts of its section, and no other source.
func TestReader(t *testing.T) {
	m := New(Options{Media: fake{t: Track{Status: "Playing", URL: "https://www.youtube.com/watch?v=1"}, ok: true}}).(module.Reader)
	s, ok := m.Read(context.Background(), map[string]string{"youtube.com": "Tube"}, core.SourceRef{Name: Source})
	if got, _ := s.Get("source"); !ok || s.Name != "playing" || got != "Tube" {
		t.Errorf("read: %+v %v", s, ok)
	}
	if s, ok := New(Options{}).(module.Reader).Read(context.Background(), nil, core.SourceRef{Name: Source}); !ok || s.Name != "none" {
		t.Errorf("no driver: %+v %v", s, ok)
	}
	if _, ok := m.Read(context.Background(), nil, core.SourceRef{Name: "exec"}); ok {
		t.Error("read another source")
	}
}

// player is playerctld's active player. A pause or a play changes its
// status.
type player struct {
	mu     sync.Mutex
	bus    string
	status string
	calls  []string
}

func (p *player) Active(context.Context) (string, string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bus, p.status, p.bus != "", nil
}
func (p *player) Pause(_ context.Context, bus string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, "pause "+bus)
	p.status = "Paused"
	return nil
}
func (p *player) Play(_ context.Context, bus string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, "play "+bus)
	p.status = "Playing"
	return nil
}

func (p *player) set(bus, status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bus, p.status = bus, status
}

func (p *player) took() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.calls
	p.calls = nil
	return out
}

const spotify = "org.mpris.MediaPlayer2.spotify"

// stateOf gives the name and the player of an action's result.
func stateOf(r core.Result) string {
	if r.State == nil {
		return "<nil>"
	}
	if p, ok := r.State.Get("player"); ok {
		return r.State.Name + " " + p
	}
	return r.State.Name
}

// pause-playing pauses only a player that plays, and holds the pause;
// resume plays it again once, only while the pause holds; forget-pause
// drops it.
func TestActions(t *testing.T) {
	h := modtest.New(t0)
	defer h.Close()
	p := &player{bus: spotify, status: "Paused"}
	h.Mount(New(Options{Player: p}), nil)
	run := func(a string) string {
		r := h.Run(core.ActionRef{Name: a})
		if r.Failed() {
			t.Errorf("%s: %+v", a, r)
		}
		return stateOf(r)
	}
	for _, c := range []struct {
		setup  func()
		action string
		want   string
		calls  []string
	}{
		{nil, PausePlaying, "idle", nil},
		{nil, Resume, "none", nil},
		{func() { p.set(spotify, "Playing") }, PausePlaying, "paused spotify", []string{"pause " + spotify}},
		{nil, Resume, "playing spotify", []string{"play " + spotify}},
		{nil, Resume, "none", nil},
		// The pause does not hold: the user played the player.
		{nil, PausePlaying, "paused spotify", []string{"pause " + spotify}},
		{func() { p.set(spotify, "Playing") }, Resume, "gone spotify", nil},
		{nil, PausePlaying, "paused spotify", []string{"pause " + spotify}},
		{nil, ForgetPause, "forgot spotify", nil},
		{nil, ForgetPause, "none", nil},
		{nil, Resume, "none", nil},
	} {
		if c.setup != nil {
			c.setup()
		}
		if got := run(c.action); got != c.want {
			t.Errorf("%s: %s, want %s", c.action, got, c.want)
		}
		if got := p.took(); !slices.Equal(got, c.calls) {
			t.Errorf("%s: calls %q, want %q", c.action, got, c.calls)
		}
	}
	none := modtest.New(t0)
	defer none.Close()
	none.Mount(New(Options{}), nil)
	if got := none.Run(core.ActionRef{Name: PausePlaying}); got.Code != 1 || got.Stderr != "no player control" || !got.Missing {
		t.Errorf("no player control: %+v", got)
	}
}

// At each fire of the topic, the module checks its pause: another
// active player, or a play after a check saw the player paused, drops
// it, with one log line.
func TestTheTopicChecksThePause(t *testing.T) {
	for _, c := range []struct {
		name  string
		moves func(h *modtest.Host, p *player)
		log   string
	}{
		{"another player", func(h *modtest.Host, p *player) {
			p.set("org.mpris.MediaPlayer2.vlc", "Playing")
			h.OnLoop(func() { h.Fire(Topic) })
		},
			"media: another player is active; tally forgets its pause of spotify"},
		{"no player", func(h *modtest.Host, p *player) { p.set("", ""); h.OnLoop(func() { h.Fire(Topic) }) },
			"media: another player is active; tally forgets its pause of spotify"},
		{"a play after a pause", func(h *modtest.Host, p *player) {
			h.OnLoop(func() { h.Fire(Topic) })
			p.set(spotify, "Playing")
			h.OnLoop(func() { h.Fire(Topic) })
		}, "media: spotify plays again; tally forgets its pause"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := modtest.New(t0)
			defer h.Close()
			p := &player{bus: spotify, status: "Playing"}
			h.Mount(New(Options{Player: p}), nil)
			h.Run(core.ActionRef{Name: PausePlaying})
			// A play before a check saw the pause is not the user's: the
			// player can tell its pause late.
			p.set(spotify, "Playing")
			h.OnLoop(func() { h.Fire(Topic) })
			p.set(spotify, "Paused")
			if l := h.Logs(); len(l) != 0 {
				t.Fatalf("logs %q", l)
			}
			c.moves(h, p)
			h.Settle()
			if l := h.Logs(); !slices.Equal(l, []string{c.log}) {
				t.Errorf("logs %q, want %q", l, c.log)
			}
			if got := stateOf(h.Run(core.ActionRef{Name: Resume})); got != "none" {
				t.Errorf("resume after the check: %s", got)
			}
		})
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
