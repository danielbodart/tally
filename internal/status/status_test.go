package status

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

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
	ParseLevel []struct {
		Stdout string
		Level  *struct {
			Value float64
			Muted bool
		}
	}
	ParseBalance []struct {
		Stdout  string
		Balance *float64
	}
	ParseTrack []struct {
		Stdout string
		Hosts  string
		Track  *struct {
			Status, Source, Title, Artist string
			Position, Length              *float64
			Art                           *string
		}
	}
	SiteName []struct {
		URL   string
		Hosts string
		Site  *string
	}
	Hosts       map[string]map[string]string
	FirstPlayer []struct {
		Busctl string
		Player *string
	}
	MediaArgv       []string
	PlayerNamesArgv []string
	MediaFaces      map[string]map[string]string
	AtemFaces       map[string]map[string]string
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
		got := OutputLines(str(c.Stdout))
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
		got := faceJS(SelectFace(k.Face, k.States, str(c.Stdout)))
		if !same(got, c.Face) {
			t.Errorf("%s %q: got %v, want %v", c.Name, str(c.Stdout), got, c.Face)
		}
	}
}

func TestParseLevel(t *testing.T) {
	for _, c := range load(t).ParseLevel {
		v, muted, ok := ParseLevel(c.Stdout)
		if ok != (c.Level != nil) || ok && (v != c.Level.Value || muted != c.Level.Muted) {
			t.Errorf("%q: got %v %v %v, want %+v", c.Stdout, v, muted, ok, c.Level)
		}
	}
}

func TestParseBalance(t *testing.T) {
	for _, c := range load(t).ParseBalance {
		v, ok := ParseBalance(c.Stdout)
		if ok != (c.Balance != nil) || ok && v != *c.Balance {
			t.Errorf("%q: got %v %v, want %v", c.Stdout, v, ok, c.Balance)
		}
	}
}

func TestParseTrack(t *testing.T) {
	v := load(t)
	for _, c := range v.ParseTrack {
		got, ok := ParseTrack(c.Stdout, v.Hosts[c.Hosts])
		w := c.Track
		if ok != (w != nil) {
			t.Errorf("%q: got %+v %v, want %+v", c.Stdout, got, ok, w)
			continue
		}
		if !ok {
			continue
		}
		bad := got.Status != w.Status || got.Source != w.Source || got.Title != w.Title || got.Artist != w.Artist ||
			got.HasPosition != (w.Position != nil) || got.HasLength != (w.Length != nil) || got.Art != str(w.Art) ||
			(w.Position != nil && got.Position != *w.Position) || (w.Length != nil && got.Length != *w.Length)
		if bad {
			t.Errorf("%q: got %+v, want %+v", c.Stdout, got, *w)
		}
	}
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
	if d := config.DefaultHosts(); len(d) != len(v.Hosts["default"]) {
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

func TestFirstPlayer(t *testing.T) {
	for _, c := range load(t).FirstPlayer {
		got, ok := FirstPlayer(c.Busctl)
		if ok != (c.Player != nil) || got != str(c.Player) {
			t.Errorf("%q: got %q %v, want %v", c.Busctl, got, ok, str(c.Player))
		}
	}
}

func TestArgvs(t *testing.T) {
	v := load(t)
	if strings.Join(MediaArgv(), "\x00") != strings.Join(v.MediaArgv, "\x00") {
		t.Errorf("media argv %q", MediaArgv())
	}
	if strings.Join(PlayerNamesArgv(), "\x00") != strings.Join(v.PlayerNamesArgv, "\x00") {
		t.Errorf("player names argv %q", PlayerNamesArgv())
	}
}

func TestFaceTables(t *testing.T) {
	v := load(t)
	for state, w := range v.MediaFaces {
		got := faceJS(view.Face{Icon: mediaFaces[state].Icon, Label: str(mediaFaces[state].Label), Sub: str(mediaFaces[state].Sub)})
		delete(got, "tone")
		want := map[string]any{}
		for k, s := range w {
			if k != "tone" {
				want[k] = s
			}
		}
		if !same(got, want) || mediaFaces[state].Tone != w["tone"] {
			t.Errorf("media %s: got %v, want %v", state, mediaFaces[state], w)
		}
	}
	for state, w := range v.AtemFaces {
		f := atemFaces[provider.FadeState(state)]
		if str(f.Sub) != w["sub"] || f.Tone != w["tone"] || f.Icon != nil || f.Label != nil {
			t.Errorf("atem %s: got %+v, want %v", state, f, w)
		}
	}
}

type fakeRunner map[string]provider.Result

func (f fakeRunner) Run(argv []string) provider.Result {
	if r, ok := f[strings.Join(argv, " ")]; ok {
		return r
	}
	return provider.Result{Code: 127, Stderr: "not found"}
}

func TestMediaStatus(t *testing.T) {
	var b struct {
		MediaStatus []struct {
			Name                    string
			Metadata, Names, Result provider.Result
		}
	}
	golden.JSON(t, "vectors/behaviour.json", &b)
	for _, c := range b.MediaStatus {
		r := fakeRunner{strings.Join(MediaArgv(), " "): c.Metadata, strings.Join(PlayerNamesArgv(), " "): c.Names}
		if got := MediaStatus(r); got != c.Result {
			t.Errorf("%s: got %+v, want %+v", c.Name, got, c.Result)
		}
	}
}

type fakeMedia struct {
	t   provider.MediaTrack
	ok  bool
	err error
}

func (f fakeMedia) Changes(context.Context) <-chan struct{} { return nil }
func (f fakeMedia) Now(context.Context) (provider.MediaTrack, bool, error) {
	return f.t, f.ok, f.err
}

func TestNativeMedia(t *testing.T) {
	tr := provider.MediaTrack{Status: "Playing", Player: "spotify", URL: "https://open.spotify.com/x",
		Title: "A\tB", Artist: "C, D", Position: 30_000_000, Length: 120_000_000, ArtURL: "https://i/x"}
	r := NativeMedia(context.Background(), fakeMedia{t: tr, ok: true})
	if r.Code != 0 || r.Stdout != "Playing\tspotify\thttps://open.spotify.com/x\tA B\tC, D\t30000000\t120000000\thttps://i/x\n" {
		t.Errorf("got %+v", r)
	}
	track, ok := ParseTrack(r.Stdout, config.DefaultHosts())
	if !ok || track.Source != "Spotify" || track.Position != 30 || track.Length != 120 || track.Title != "A B" {
		t.Errorf("track %+v", track)
	}
	tr.Position, tr.Length = -1, -1
	if r := NativeMedia(context.Background(), fakeMedia{t: tr, ok: true}); !strings.Contains(r.Stdout, "C, D\t\t\thttps") {
		t.Errorf("unknown times: %q", r.Stdout)
	}
	if r := NativeMedia(context.Background(), fakeMedia{}); r != (provider.Result{Code: 1, Stderr: NoPlayer}) {
		t.Errorf("no player: %+v", r)
	}
	if r := NativeMedia(context.Background(), fakeMedia{err: errors.New("no bus")}); r != (provider.Result{Code: 1, Stderr: "no bus"}) {
		t.Errorf("error: %+v", r)
	}
	if s := Show(config.Status{Media: true}, fakeMedia{}); strings.Join(s, " ") != "media" {
		t.Errorf("show %q", s)
	}
	if s := Show(config.Status{Media: true}, nil); s[0] != "playerctl" {
		t.Errorf("show %q", s)
	}
}

// The tests of test/state.test.ts and test/media.test.ts.

func TestStateTests(t *testing.T) {
	k := keyOf(t, map[string]any{"icon": "speaker", "label": "Speakers"}, map[string]any{
		"Speakers": map[string]any{"sub": "Active", "tone": "active"},
		"muted":    map[string]any{"icon": "speaker-off", "sub": "Muted", "tone": "alert"},
		"live":     map[string]any{"sub": "{1}"},
		"default":  map[string]any{"sub": "Ready"},
	})
	if f := SelectFace(k.Face, k.States, "Speakers\n"); f.Sub != "Active" || f.Tone != "active" || f.Label != "Speakers" {
		t.Errorf("exact line: %+v", f)
	}
	if f := SelectFace(k.Face, k.States, "Headset\n"); f.Sub != "Ready" || f.Tone != "idle" {
		t.Errorf("default: %+v", f)
	}
	if f := SelectFace(k.Face, k.States, ""); f.Sub != "Ready" {
		t.Errorf("no output: %+v", f)
	}
	if f := SelectFace(k.Face, k.States, "muted 100"); f.Sub != "Muted" || f.Icon != config.BuiltinIcon("speaker-off") {
		t.Errorf("first word: %+v", f)
	}
	if f := SelectFace(k.Face, k.States, "live\nspotify"); f.Sub != "spotify" {
		t.Errorf("placeholder: %+v", f)
	}
	if f := SelectFace(k.Face, k.States, "live"); f.Sub != "" || f.Label != "Speakers" {
		t.Errorf("empty placeholder: %+v", f)
	}
}

func mediaKey(t *testing.T, extra string) *config.MediaKey {
	t.Helper()
	cfg, err := config.Parse([]byte(`{"keys": [{"kind": "media"` + extra + `}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Keys[0].(*config.MediaKey)
}

func TestMediaFace(t *testing.T) {
	k := mediaKey(t, "")
	playing := &Track{Status: "playing", Source: "Spotify"}
	if f := MediaFace(k, playing, ""); f.Icon != config.BuiltinIcon("pause") || f.Label != "Spotify" || f.Sub != "Playing" || f.Tone != "idle" || f.HasBackground {
		t.Errorf("playing: %+v", f)
	}
	if f := MediaFace(k, &Track{Status: "paused", Source: "YouTube"}, ""); f.Icon != config.BuiltinIcon("play") || f.Label != "YouTube" || f.Sub != "Paused" {
		t.Errorf("paused: %+v", f)
	}
	if f := MediaFace(k, nil, "data:x"); f.Icon != config.BuiltinIcon("play") || f.Label != "Media" || f.Sub != "No player" || f.Tone != "dim" || f.HasBackground {
		t.Errorf("none: %+v", f)
	}
	if f := MediaFace(k, playing, "data:x"); !f.HasBackground || f.Background != (view.Background{Image: "data:x", Overlay: 0.55}) {
		t.Errorf("cover: %+v", f)
	}
	if f := MediaFace(mediaKey(t, `, "art": false`), playing, "data:x"); f.HasBackground {
		t.Errorf("art false: %+v", f)
	}
	if f := MediaFace(mediaKey(t, `, "states": {"paused": {"tone": "on"}}`), &Track{Status: "paused", Source: "X"}, ""); f.Tone != "on" {
		t.Errorf("state tone: %+v", f)
	}
	// A key-level label replaces the source, but not in "none"; a key-level
	// sub never shows.
	k = mediaKey(t, `, "label": "Music", "sub": "x", "tone": "live"`)
	if f := MediaFace(k, playing, ""); f.Label != "Music" || f.Sub != "Playing" || f.Tone != "live" {
		t.Errorf("key face: %+v", f)
	}
	if f := MediaFace(k, nil, ""); f.Label != "Media" || f.Tone != "dim" {
		t.Errorf("key face none: %+v", f)
	}
}

func TestAtemFace(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"keys": [{"kind": "atem-fade-to-black", "host": "h"},
		{"kind": "atem-fade-to-black", "host": "h", "label": "FTB {0}", "states": {"live": {"tone": "on"}, "default": {"sub": "D"}}}]}`))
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
