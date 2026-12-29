// Package media is the media module. It gives:
//
//   - the source "media": the last active media player. Its name is
//     "playing", "paused", "stopped", or "none" with no player. Its
//     fields are "player", "url", "source", "title", "artist", "album",
//     "art" (the cover's URL), "position" and "length" (in seconds). A
//     field that is not known is not there. "source" is the site of the
//     URL (open.spotify.com is "Spotify"), else the player, else "Media".
//   - the topic "media": the player, its state or its track changes.
//   - the actions "media.pause-playing", "media.resume" and
//     "media.forget-pause": see pauseAction, resumeAction and
//     forgetAction. The module holds the pause of pause-playing until
//     resume or forget-pause, or until it does not hold: another player
//     is the active one, or the player plays after the module saw it
//     paused. It checks that at each fire of its topic.
//
// Its section "media" can give "hosts": host names to site names, over
// the defaults. The driver is in Options: on Linux, MPRIS (see Linux).
package media

import (
	"context"
	"strings"
	"sync"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The names of the module.
const (
	Name         = "media"
	Source       = "media"
	Topic        = "media"
	PausePlaying = "media.pause-playing"
	Resume       = "media.resume"
	ForgetPause  = "media.forget-pause"
)

// NoPlayer is the failure of the source when no player runs, as
// playerctl said it.
const NoPlayer = "No players found"

// Track is what the active player plays. Position and Length are in
// microseconds; -1 is not known.
type Track struct {
	// Status is "Playing", "Paused" or "Stopped", as MPRIS gives it.
	Status, Player, URL, Title, Artist, Album, ArtURL string
	Position, Length                                  int64
}

// Media is the driver of the source and the topic.
type Media interface {
	// Changes tells when the active player changes, or its state or its
	// track (not on seeks). One value at each (re)connect. The channel
	// closes when ctx ends.
	Changes(ctx context.Context) <-chan struct{}
	// Now gives the active player's track. ok is false when there is no
	// player.
	Now(ctx context.Context) (t Track, ok bool, err error)
}

// Player is the driver of the actions.
type Player interface {
	// Active gives the bus name of the active player and its state:
	// "Playing", "Paused" or "Stopped". ok is false when there is no
	// player.
	Active(ctx context.Context) (bus, status string, ok bool, err error)
	Pause(ctx context.Context, bus string) error
	Play(ctx context.Context, bus string) error
}

// Options are the drivers. A nil Media gives no player and no events; a
// nil Player makes the actions fail.
type Options struct {
	Media  Media
	Player Player
}

// New gives the media module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct {
	o Options
}

func (*mod) Name() string { return Name }

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: []string{Source}, Actions: []string{PausePlaying, Resume, ForgetPause}, Topics: []string{Topic}}
}

// Moved are the forms of the old media key, and where they went.
var Moved = map[string]string{
	"kind.media":     `a key with "status": {"source": "media"}, "image": "{art}" and a state for each of playing, paused, stopped and none; see the README`,
	"status.media":   `{"source": "media"}`,
	"refresh.player": `"media"`,
	"key.art":        `"image": "{art}"`,
	"key.artOverlay": `"imageOverlay"`,
	"key.hosts":      `the "hosts" of the "media" section`,
	"panel.hosts":    `the "hosts" of the "media" section`,
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Moved: Moved}
}

// check reads the "media" section: {"hosts": {host: site}}.
func check(o *jsonx.Object, _ module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	o = jsonx.Obj(o, "config.media", "hosts")
	return Hosts(o.Get("hosts"), "config.media.hosts"), nil
}

// Hosts reads a map of host names to site names, over the defaults.
// Only a check that defers jsonx.Catch can call it.
func Hosts(v any, path string) map[string]string {
	hosts := DefaultHosts()
	if !jsonx.Defined(v) {
		return hosts
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object from host name to site name")
	}
	for _, h := range o.Keys() {
		hosts[jsLower(h)] = jsonx.Str(o.Get(h), path+"."+h)
	}
	return hosts
}

// DefaultHosts gives a new copy of the default map from a host name to a
// site name.
func DefaultHosts() map[string]string {
	return map[string]string{
		"youtube.com":       "YouTube",
		"music.youtube.com": "YouTube Music",
		"youtu.be":          "YouTube",
		"open.spotify.com":  "Spotify",
		"soundcloud.com":    "SoundCloud",
		"twitch.tv":         "Twitch",
		"vimeo.com":         "Vimeo",
		"netflix.com":       "Netflix",
		"bbc.co.uk":         "BBC",
	}
}

// jsLower is JavaScript's toLowerCase for host names. It is Go's
// strings.ToLower, except that U+0130 gives "i" and a combining dot, as
// in JavaScript. The final sigma rule of JavaScript is not copied.
func jsLower(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307"))
}

func (m *mod) Mount(h module.Host, parsed any) func() {
	hosts, _ := parsed.(map[string]string)
	if hosts == nil {
		hosts = DefaultHosts()
	}
	h.Source(Source, source{h: h, media: m.o.Media, hosts: hosts})
	k := &keeper{p: m.o.Player}
	h.Action(PausePlaying, pauseAction{k})
	h.Action(Resume, resumeAction{k})
	h.Action(ForgetPause, forgetAction{k})
	fire := h.Topic(Topic)
	h.Listen(Topic, func() { k.check(h) })
	ctx, cancel := context.WithCancel(context.Background())
	if m.o.Media != nil {
		ch := m.o.Media.Changes(ctx)
		// The reader is the module's own goroutine: it does not count as
		// work, only its fires do.
		go func() {
			for range ch {
				fire()
			}
		}()
	}
	return cancel
}

// Read reads the state of the active player once: the state, and the
// result for the failure log. No player, or a driver error, gives the
// state "none" and a failure.
func Read(ctx context.Context, m Media, hosts map[string]string) (state.State, core.Result) {
	r := core.Result{Name: Source}
	if m == nil {
		r.Code, r.Stderr = 1, NoPlayer
		return state.New("none"), r
	}
	t, ok, err := m.Now(ctx)
	switch {
	case err != nil:
		r.Code, r.Stderr = 1, err.Error()
		return state.New("none"), r
	case !ok:
		r.Code, r.Stderr = 1, NoPlayer
		return state.New("none"), r
	}
	return StateOf(t, hosts), r
}

// StateOf gives the state of a track.
func StateOf(t Track, hosts map[string]string) state.State {
	name := strings.ToLower(strings.TrimSpace(t.Status))
	switch name {
	case "playing", "paused", "stopped":
	default:
		return state.New("none")
	}
	s := state.State{Name: name, Values: map[string]string{}}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			s.Values[k] = v
		}
	}
	player := t.Player
	if player == "playerctld" {
		player = ""
	}
	set("player", player)
	set("url", t.URL)
	set("title", t.Title)
	set("artist", t.Artist)
	set("album", t.Album)
	set("art", t.ArtURL)
	switch site, ok := SiteName(t.URL, hosts); {
	case ok:
		set("source", site)
	case player != "":
		set("source", player)
	default:
		set("source", "Media")
	}
	if t.Position >= 0 {
		set("position", jsfmt.String(float64(t.Position)/1e6))
	}
	if t.Length > 0 {
		set("length", jsfmt.String(float64(t.Length)/1e6))
	}
	return s
}

// SiteName gives the site name of a URL's host: the host, or the host
// without "www." or a parent domain, in the map. The bare top level
// domain is never looked up. The host is read by WHATWG URL rules.
func SiteName(url string, hosts map[string]string) (string, bool) {
	host, ok := Hostname(url)
	if !ok || host == "" {
		return "", false
	}
	host = strings.ToLower(host)
	parts := strings.Split(strings.TrimPrefix(host, "www."), ".")
	for i := 0; i < len(parts)-1; i++ {
		if name := hosts[strings.Join(parts[i:], ".")]; name != "" {
			return name, true
		}
	}
	return "", false
}

// source is the source "media". Refreshes while it reads give one more
// read, not many.
type source struct {
	h     module.Host
	media Media
	hosts map[string]string
}

func (s source) Open(env core.Env, emit func(state.State)) core.Handle {
	h, m, hosts := s.h, s.media, s.hosts
	sh := &handle{}
	sh.serial = core.NewSerial(func(done func()) {
		h.Spawn(func(ctx context.Context) func() {
			st, r := Read(ctx, m, hosts)
			return func() {
				if env.Report != nil {
					env.Report(r)
				}
				emit(st)
				// The emit posts; done comes after it.
				h.Post(done)
			}
		})
	})
	sh.serial.Run(nil)
	return sh
}

// Topics is the natural trigger of the source: the media topic. A
// wait on the media source refreshes it at each change of the player.
func (s source) Topics([]string) []string { return []string{Topic} }

var _ core.Topical = source{}

type handle struct{ serial *core.Serial }

func (h *handle) Refresh(done func()) { h.serial.Run(done) }
func (h *handle) Close()              {}

// keeper holds the pause of pause-playing: the bus name of the player
// that it paused, while the pause holds, or "". Actions run off the
// loop, so a mutex guards it.
type keeper struct {
	p  Player
	mu sync.Mutex
	// paused is the bus name of the player, or "". sawPaused tells that
	// a check after the pause saw the player paused: a play after that
	// is the user's.
	paused    string
	sawPaused bool
	// gen counts the pauses and the forgets, so that a late result of
	// an old pause or check changes nothing.
	gen int
}

// forget drops the pause and gives the bus name of the player that it
// held, or "". The caller holds mu.
func (k *keeper) forget() string {
	bus := k.paused
	k.paused, k.sawPaused = "", false
	k.gen++
	return bus
}

// PlayerName gives the name of a player for the log: "spotify" for
// org.mpris.MediaPlayer2.spotify.
func PlayerName(bus string) string { return strings.TrimPrefix(bus, "org.mpris.MediaPlayer2.") }

// playerState is the state of an action's result: name, with the fields
// "bus" and "player" of the player.
func playerState(name, bus string) *state.State {
	s := state.New(name, "bus", bus, "player", PlayerName(bus))
	return &s
}

type pauseAction struct{ k *keeper }

// Do pauses the active player if it plays, and holds the pause. It
// drops the pause that it held before. The state of the result is
// "paused" with the fields "bus" and "player", or "idle" when nothing
// plays.
func (a pauseAction) Do(ctx context.Context, _ core.Exec, _ []string) core.Result {
	r := core.Result{Name: PausePlaying}
	a.k.mu.Lock()
	a.k.forget()
	gen := a.k.gen
	a.k.mu.Unlock()
	if a.k.p == nil {
		r.Code, r.Stderr, r.Missing = 1, "no player control", true
		return r
	}
	bus, status, ok, err := a.k.p.Active(ctx)
	switch {
	case err != nil:
		r.Code, r.Stderr = 1, err.Error()
		return r
	case !ok || status != "Playing":
		idle := state.New("idle")
		r.State = &idle
		return r
	}
	if err := a.k.p.Pause(ctx, bus); err != nil {
		r.Code, r.Stderr = 1, err.Error()
		return r
	}
	a.k.mu.Lock()
	if gen == a.k.gen {
		a.k.paused, a.k.sawPaused = bus, false
	}
	a.k.mu.Unlock()
	r.State = playerState("paused", bus)
	return r
}

type resumeAction struct{ k *keeper }

// Do plays the player that pause-playing paused, if its pause still
// holds: it is the active player and it is paused. It drops the pause
// in any case. The state of the result is "playing" (it played it),
// "gone" (the pause did not hold), both with the fields "bus" and
// "player", or "none" (no pause).
func (a resumeAction) Do(ctx context.Context, _ core.Exec, _ []string) core.Result {
	r := core.Result{Name: Resume}
	a.k.mu.Lock()
	bus := a.k.forget()
	a.k.mu.Unlock()
	if bus == "" {
		none := state.New("none")
		r.State = &none
		return r
	}
	r.State = playerState("gone", bus)
	if a.k.p == nil {
		r.Code, r.Stderr, r.Missing = 1, "no player control", true
		return r
	}
	now, status, ok, err := a.k.p.Active(ctx)
	switch {
	case err != nil:
		r.Code, r.Stderr = 1, err.Error()
		return r
	case !ok || now != bus || status != "Paused":
		return r
	}
	if err := a.k.p.Play(ctx, bus); err != nil {
		r.Code, r.Stderr = 1, err.Error()
		return r
	}
	r.State = playerState("playing", bus)
	return r
}

type forgetAction struct{ k *keeper }

// Do drops the pause of pause-playing, also one that runs now. The
// state of the result is "forgot" with the fields "bus" and "player",
// or "none" when there was no pause.
func (a forgetAction) Do(context.Context, core.Exec, []string) core.Result {
	r := core.Result{Name: ForgetPause}
	a.k.mu.Lock()
	bus := a.k.forget()
	a.k.mu.Unlock()
	if bus == "" {
		none := state.New("none")
		r.State = &none
		return r
	}
	r.State = playerState("forgot", bus)
	return r
}

// check runs on the loop at a fire of the topic: the module forgets
// its pause when another player is the active one, or when the player
// plays after a check saw it paused.
func (k *keeper) check(h module.Host) {
	k.mu.Lock()
	gen, bus := k.gen, k.paused
	k.mu.Unlock()
	if bus == "" || k.p == nil {
		return
	}
	p := k.p
	h.Spawn(func(ctx context.Context) func() {
		now, status, ok, err := p.Active(ctx)
		return func() {
			k.mu.Lock()
			defer k.mu.Unlock()
			if err != nil || gen != k.gen || k.paused != bus {
				return
			}
			switch {
			case !ok || now != bus:
				h.Log("media: another player is active; tally forgets its pause of " + PlayerName(bus))
				k.forget()
			case status == "Paused":
				k.sawPaused = true
			case status == "Playing" && k.sawPaused:
				h.Log("media: " + PlayerName(bus) + " plays again; tally forgets its pause")
				k.forget()
			}
		}
	})
}

// Samples are sample states of the source, for `tally render`. The
// cover's URL is SampleArt.
func (*mod) Samples(src string) []module.Sample {
	if src != Source {
		return nil
	}
	track := func(name string, art bool) state.State {
		s := state.New(name, "source", "Spotify", "title", "Below zero", "artist", "Kimo Sounds")
		if art {
			s.Values["art"] = module.SampleArt
		}
		return s
	}
	return []module.Sample{
		{Name: "playing-art", State: track("playing", true)},
		{Name: "paused-art", State: track("paused", true)},
		{Name: "playing", State: track("playing", false)},
		{Name: "no-player", State: state.New("none")},
	}
}

// Read reads the media source once, for `tally render --live`. No
// player gives the state "none".
func (m *mod) Read(ctx context.Context, parsed any, ref core.SourceRef) (state.State, bool) {
	if ref.Name != Source {
		return state.State{}, false
	}
	hosts, _ := parsed.(map[string]string)
	if hosts == nil {
		hosts = DefaultHosts()
	}
	s, _ := Read(ctx, m.o.Media, hosts)
	return s, true
}
