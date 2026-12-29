package engine

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/look/view"
)

// waitFor waits until a test of the surface is true. It is for the
// events of goroutines that the engine does not count (the ATEM state).
func (g *rig) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; !ok(); i++ {
		if i > 1_000_000 {
			t.Fatalf("never: %s", what)
		}
		g.settle()
		runtime.Gosched()
	}
}

func (g *rig) face(i int) view.Face {
	k, _ := g.s.key(i)
	return k.Face
}

func TestKeysShowStatusAfterPressAndTrigger(t *testing.T) {
	current := "Headset"
	var g *rig
	g = newRig(t, `{"keys": [{"label": "Speakers", "press": ["audio-switch", "Speakers"],
		"status": ["audio-switch", "--current"],
		"states": {"Speakers": {"sub": "Active", "tone": "active"}, "default": {"sub": "Ready"}},
		"refresh": ["audio"]}]}`, map[string]func([]string) command.Output{
		"audio-switch --current": func([]string) command.Output { return command.Output{Stdout: current + "\n"} },
		"audio-switch Speakers":  func([]string) command.Output { current = "Speakers"; return command.Output{} },
	})
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Sub != "Ready" || f.Label != "Speakers" {
		t.Errorf("start: %+v", f)
	}
	if k, ok := g.s.key(1); !ok || k.Kind != view.KeyBlank {
		t.Errorf("key 1: %+v %v", k, ok)
	}
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	if c := g.r.took(); !slices.Equal(c, []string{"audio-switch --current", "audio-switch Speakers", "audio-switch --current"}) {
		t.Errorf("calls %q", c)
	}
	if f := g.face(0); f.Sub != "Active" || f.Tone != "active" {
		t.Errorf("after press: %+v", f)
	}
	current = "Headset"
	g.t.fire("audio")
	g.settle()
	if f := g.face(0); f.Sub != "Ready" {
		t.Errorf("after trigger: %+v", f)
	}
	// Key up and other keys do nothing.
	g.e.Feed(input.Event{Kind: input.KeyUp, Index: 0})
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 1})
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 99})
	g.settle()
	if n := len(g.r.took()); n != 4 {
		t.Errorf("%d calls", n)
	}
	if k, _ := g.s.key(0); k.Area != (view.KeyArea{}) || k.Kind != view.KeyFace {
		t.Errorf("key %+v", k)
	}
}

func TestFailedPressWarnsThenNot(t *testing.T) {
	g := newRig(t, `{"keyArea": {"inset": 3, "offset": {"x": -3}}, "keys": [{"label": "Next", "press": ["playerctl", "next"]}]}`,
		map[string]func([]string) command.Output{
			"playerctl next": func([]string) command.Output { return command.Output{Code: 1, Stderr: "x\nNo players found\n"} },
		})
	g.e.Start()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	k, _ := g.s.key(0)
	if !k.Face.Warn || k.Face.Label != "Next" || k.Area != (view.KeyArea{Inset: 3, X: -3}) {
		t.Errorf("warn: %+v", k)
	}
	g.advance(1499 * time.Millisecond)
	if !g.face(0).Warn {
		t.Errorf("warn ended early")
	}
	g.advance(time.Millisecond)
	if g.face(0).Warn {
		t.Errorf("still warns after 1.5 s")
	}
	// A press failure logs every time, with the last stderr line.
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	want := "key 0 press: playerctl next exited 1: No players found"
	if l := g.logs.all(); len(l) != 2 || l[0] != want || l[1] != want {
		t.Errorf("logs %q", l)
	}
	// Each failure starts the time again.
	g.advance(time.Second)
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	g.advance(time.Second)
	if !g.face(0).Warn {
		t.Errorf("the second failure did not start the time again")
	}
	g.advance(500 * time.Millisecond)
	if g.face(0).Warn {
		t.Errorf("still warns")
	}
}

func TestDialTicksCoalesce(t *testing.T) {
	hold := make(chan struct{})
	volume := 16.0
	var g *rig
	g = newRig(t, `{"dials": [{"turn": ["deck-audio", "sink", "{direction}", "{step}"], "step": 2,
		"status": ["deck-audio", "sink", "status"], "panel": {"kind": "level", "label": "Volume"}}]}`,
		map[string]func([]string) command.Output{"*": func(argv []string) command.Output {
			if argv[2] == "up" {
				g.r.hold(hold)
				v := 0.0
				for _, c := range argv[3] {
					v = v*10 + float64(c-'0')
				}
				volume += v
			}
			return command.Output{Stdout: "live\nlevel=" + strconv.FormatFloat(volume, 'f', -1, 64) + "\n"}
		}})
	g.e.Start()
	g.settle()
	if p := g.s.panel(0); p.Kind != view.PanelLevel || p.Level.Value != 16 || !p.Level.HasValue || p.Level.Label != "Volume" {
		t.Errorf("start: %+v", p)
	}
	for _, n := range []int{1, 1, 2} {
		g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: n})
	}
	waitParked(g.e, 1)
	release(g.e, hold)
	waitParked(g.e, 1)
	release(g.e, hold)
	g.settle()
	if c := g.r.took(); !slices.Equal(c, []string{"deck-audio sink status", "deck-audio sink up 2", "deck-audio sink up 6"}) {
		t.Errorf("calls %q", c)
	}
	if p := g.s.panel(0); p.Level.Value != 24 {
		t.Errorf("panel %+v", p.Level)
	}
	if p := g.s.panel(1); p.Kind != view.PanelBlank || p.Last {
		t.Errorf("dial 1 %+v", p)
	}
	if p := g.s.panel(3); p.Kind != view.PanelBlank || !p.Last {
		t.Errorf("dial 3 %+v", p)
	}
}

func TestEmptyTurnOutputAsksStatus(t *testing.T) {
	g := newRig(t, `{"dials": [null, null, null, {"turn": ["playerctl", "position", "{step}{direction}"],
		"directions": {"left": "-", "right": "+"}, "step": 5, "status": ["now"], "panel": {"kind": "now-playing"}}]}`,
		map[string]func([]string) command.Output{
			"playerctl position 5+": out(""),
			"now":                   out("playing\nsource=spotify\ntitle=Song\nartist=Band\nposition=1\nlength=10\n"),
		})
	g.e.Start()
	g.settle()
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 3, Ticks: 1})
	g.settle()
	if c := g.r.took(); !slices.Equal(c, []string{"now", "playerctl position 5+", "now"}) {
		t.Errorf("calls %q", c)
	}
	p := g.s.panel(3)
	tr := p.NowPlaying.Track
	if !p.Last || !p.NowPlaying.HasTrack || tr.Source != "spotify" || tr.Title != "Song" || tr.Artist != "Band" || tr.Status != "playing" {
		t.Errorf("panel %+v", p)
	}
	if !tr.HasProgress || tr.Progress != 0.1 {
		t.Errorf("progress %v %v", tr.Progress, tr.HasProgress)
	}
	// While it plays, the bar moves once a second, from the time of the output.
	g.advance(999 * time.Millisecond)
	if g.s.panel(3).NowPlaying.Track.Progress != 0.1 {
		t.Errorf("drew before a second")
	}
	g.advance(time.Millisecond)
	if p := g.s.panel(3).NowPlaying.Track.Progress; p != 0.2 {
		t.Errorf("after 1 s: %v", p)
	}
	g.advance(20 * time.Second)
	if p := g.s.panel(3).NowPlaying.Track.Progress; p != 1 {
		t.Errorf("capped: %v", p)
	}
}

func TestNowPlayingTicker(t *testing.T) {
	line := "playing\nsource=spotify\ntitle=Song\nartist=Band\nposition=0\nlength=100\n"
	g := newRig(t, `{"dials": [{"press": ["p"], "status": ["now"], "panel": {"kind": "now-playing"}}]}`,
		map[string]func([]string) command.Output{
			"now": func([]string) command.Output { return command.Output{Stdout: line} },
			"p":   func([]string) command.Output { return command.Output{Stdout: line} },
		})
	g.e.Start()
	g.settle()
	if g.clk.Pending() != 1 {
		t.Fatalf("%d timers", g.clk.Pending())
	}
	// Paused: no ticker, and no time added.
	line = "paused\nsource=spotify\ntitle=Song\nartist=Band\nposition=5\nlength=100\n"
	g.e.Feed(input.Event{Kind: input.StripTap, Index: 0})
	g.settle()
	if g.clk.Pending() != 0 {
		t.Errorf("ticker on while paused")
	}
	g.advance(10 * time.Second)
	if p := g.s.panel(0).NowPlaying.Track; p.Progress != 0.05 || p.Status != "paused" {
		t.Errorf("paused: %+v", p)
	}
	// No length: no ticker, no progress.
	// Dial 0 is a chord dial: it presses on release.
	line = "playing\nsource=spotify\ntitle=Song\nartist=Band\nposition=5\nlength=0\n"
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.settle()
	if g.clk.Pending() != 0 || g.s.panel(0).NowPlaying.Track.HasProgress {
		t.Errorf("no length: %+v", g.s.panel(0))
	}
	// A dial up with no push and a strip tap on no dial do nothing.
	n := len(g.r.took())
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.e.Feed(input.Event{Kind: input.StripTap, Index: 2})
	g.settle()
	if len(g.r.took()) != n {
		t.Errorf("dial up acted")
	}
}

// atemKey is a fade-to-black key: a generic key on the atem source and
// action.
const atemKey = `{"keys": [{"label": "Fade to black", "icon": "fade-to-black", "status": {"source": "atem"},
	"press": {"action": "atem.fade"}, "states": {"offline": {"sub": "Offline", "tone": "dim"}, "live": {"sub": "Live", "tone": "on"},
	"black": {"sub": "Black", "tone": "alert", "blink": true}, "fading": {"sub": "Fading", "tone": "idle"}}}],
	"atem": {"switchers": {"studio": {"host": "%s"}}}}`

func TestAtemKey(t *testing.T) {
	g := newRig(t, fmt.Sprintf(atemKey, "10.0.0.227"), nil)
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Sub != "Offline" || f.Tone != "dim" || f.Label != "Fade to black" {
		t.Errorf("start: %+v", f)
	}
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.waitFor(t, "warn", func() bool { return g.face(0).Warn })
	if l := g.logs.all(); len(l) != 1 || l[0] != "key 0 press: atem.fade exited 1: atem 10.0.0.227 is offline" {
		t.Errorf("logs %q", l)
	}
	g.fade.set(atem.Live)
	g.waitFor(t, "live", func() bool { return g.face(0).Sub == "Live" })
	g.advance(1600 * time.Millisecond)
	if f := g.face(0); f.Warn || f.Sub != "Live" {
		t.Errorf("live: %+v", f)
	}
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.waitFor(t, "black", func() bool { return g.face(0).Sub == "Black" })
	if f := g.face(0); f.Tone != "alert" || f.Warn || !f.Blink {
		t.Errorf("black: %+v", f)
	}
	// No refresh after a press: no command runs.
	if c := g.r.took(); len(c) != 0 {
		t.Errorf("calls %q", c)
	}
	g.e.Stop()
	if !g.fade.closed {
		t.Errorf("the fade is not closed")
	}
}

// With no driver, the switcher is offline, and a tap fails.
func TestAtemWithoutFade(t *testing.T) {
	g := newRig(t, fmt.Sprintf(atemKey, "h"), nil, func(d *rigSetup) {
		mods, err := module.NewRegistry(command.New(command.Options{}), atem.New(atem.Options{}))
		if err != nil {
			t.Fatal(err)
		}
		d.Modules = mods
	})
	g.e.Start()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.waitFor(t, "warn", func() bool { return g.face(0).Warn })
	if f := g.face(0); f.Sub != "Offline" {
		t.Errorf("%+v", f)
	}
	if l := g.logs.all(); len(l) != 1 || l[0] != "key 0 press: atem.fade exited 1: atem h is offline" {
		t.Errorf("logs %q", l)
	}
}

// mediaKey is the media key of the README: a generic key on the media
// source.
const mediaKey = `{"status": {"source": "media"}, "refresh": ["media"], "press": ["pp"], "label": "{source}", "image": "{art}",
	"states": {"playing": {"icon": "pause", "sub": "Playing"}, "paused": {"icon": "play", "sub": "Paused"},
	"none": {"icon": "play", "label": "Media", "sub": "No player", "tone": "dim"}}}`

func TestMediaKeyCover(t *testing.T) {
	g := newRig(t, `{"keys": [`+mediaKey+`]}`, map[string]func([]string) command.Output{"pp": out("")})
	g.media.set(media.Track{Status: "Playing", Player: "spotify", URL: "https://open.spotify.com/x", Title: "T", Artist: "A",
		Position: 1, Length: 2, ArtURL: "https://i/cover.jpg"})
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Label != "Spotify" || f.Sub != "Playing" || f.HasBackground {
		t.Errorf("first: %+v", f)
	}
	if !slices.Equal(g.art.gets, []string{"https://i/cover.jpg"}) {
		t.Errorf("gets %q", g.art.gets)
	}
	g.art.resolve("https://i/cover.jpg", "data:image/jpeg;base64,AA")
	g.settle()
	if f := g.face(0); !f.HasBackground || f.Background != (view.Background{Image: "data:image/jpeg;base64,AA", Overlay: 0.55}) {
		t.Errorf("cover: %+v", f)
	}
	// In memory: no second fetch. The press refreshes.
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	if len(g.art.gets) != 1 || !g.face(0).HasBackground {
		t.Errorf("gets %q", g.art.gets)
	}
	// A cover that comes after the track changed does not draw.
	g.media.set(media.Track{Status: "Playing", Player: "spotify", Title: "T2", Artist: "A", Position: 1, Length: 2, ArtURL: "https://i/two.jpg"})
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	g.media.set(media.Track{Status: "Paused", Player: "spotify", Title: "T3", Artist: "A", Position: 1, Length: 2, ArtURL: "https://i/three.jpg"})
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	draws := g.s.draws
	g.art.resolve("https://i/two.jpg", "data:two")
	g.settle()
	if g.s.draws != draws {
		t.Errorf("a stale cover drew")
	}
	if f := g.face(0); f.HasBackground || f.Sub != "Paused" {
		t.Errorf("stale: %+v", f)
	}
	// The refresh of the key is the media topic. The media module
	// listens to it too, for the check of its pause.
	listeners := map[string]int{}
	for name, tp := range g.e.topics {
		listeners[name] = len(tp.listeners)
	}
	if len(g.e.tickers) != 0 || listeners["media"] != 2 || listeners["audio"] != 0 {
		t.Errorf("triggers %v, %d tickers", listeners, len(g.e.tickers))
	}
}

// The media source runs no command. With no player it gives "none",
// and the shared source logs once, with its name.
func TestMediaSource(t *testing.T) {
	g := newRig(t, `{"keys": [`+mediaKey+`], "dials": [null, null, null, {"status": {"source": "media"}, "refresh": ["media"], "panel": {"kind": "now-playing"}}]}`, nil)
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Sub != "No player" || f.Tone != "dim" {
		t.Errorf("no player: %+v", f)
	}
	if g.s.panel(3).NowPlaying.HasTrack {
		t.Errorf("panel has a track")
	}
	if l := g.logs.all(); !slices.Equal(l, []string{"status: media exited 1: No players found"}) {
		t.Errorf("logs %q", l)
	}
	g.media.set(media.Track{Status: "Paused", Player: "vlc", Title: "T", Position: -1, Length: -1})
	g.t.fire("media")
	g.settle()
	if f := g.face(0); f.Label != "vlc" || f.Sub != "Paused" {
		t.Errorf("vlc: %+v", f)
	}
	if p := g.s.panel(3).NowPlaying; !p.HasTrack || p.Track.Title != "T" {
		t.Errorf("panel %+v", p)
	}
	if len(g.r.took()) != 0 {
		t.Errorf("ran commands %q", g.r.took())
	}
}

func TestStatusReporter(t *testing.T) {
	code := 1
	g := newRig(t, `{"keys": [{"status": ["s"], "refresh": ["audio"]}]}`, map[string]func([]string) command.Output{
		"s": func([]string) command.Output { return command.Output{Code: code, Stderr: "bad"} },
	})
	g.e.Start()
	g.settle()
	g.t.fire("audio")
	g.settle()
	code = 0
	g.t.fire("audio")
	g.settle()
	code = 1
	g.t.fire("audio")
	g.settle()
	want := []string{"status: s exited 1: bad", "status: s exited 1: bad"}
	if l := g.logs.all(); !slices.Equal(l, want) {
		t.Errorf("logs %q", l)
	}
	// A status failure does not warn.
	if g.face(0).Warn {
		t.Errorf("warns")
	}
}

func TestRefreshWhileRunningRunsOnceMore(t *testing.T) {
	hold := make(chan struct{})
	var g *rig
	g = newRig(t, `{"keys": [{"status": ["s"], "refresh": ["audio"]}]}`, map[string]func([]string) command.Output{
		"s": func([]string) command.Output { g.r.hold(hold); return command.Output{Stdout: "x"} },
	})
	g.e.Start()
	waitParked(g.e, 1)
	for range 5 {
		g.t.fire("audio")
	}
	g.settle()
	release(g.e, hold)
	waitParked(g.e, 1)
	release(g.e, hold)
	g.settle()
	if n := len(g.r.took()); n != 2 {
		t.Errorf("%d runs", n)
	}
}

func TestDialPressFailureWarnsAndAcceptsOutput(t *testing.T) {
	// The strip shows no error view here: the test reads the panels.
	g := newRig(t, `{"theme": {"strip": {"errors": false}}, "dials": [{"press": ["mute"], "status": ["st"], "panel": {"kind": "balance", "left": "L", "right": "R"}},
		{"turn": ["t", "{direction}"], "panel": {"kind": "level", "label": "x"}}]}`,
		map[string]func([]string) command.Output{
			"st":   out("position=10"),
			"mute": func([]string) command.Output { return command.Output{Code: 2, Stdout: "position=-30\n"} },
			"t up": func([]string) command.Output { return command.Output{Code: 1, Stdout: "muted\nlevel=5"} },
		})
	g.e.Start()
	g.settle()
	g.e.Feed(input.Event{Kind: input.DialDown, Index: 0})
	g.e.Feed(input.Event{Kind: input.DialUp, Index: 0})
	g.settle()
	p := g.s.panel(0)
	if !p.Warn || p.Balance.Position != -30 || !p.Balance.HasPosition || p.Balance.Left != "L" {
		t.Errorf("panel %+v", p)
	}
	if c := g.r.took(); !slices.Equal(c, []string{"st", "mute"}) {
		t.Errorf("calls %q", c)
	}
	// A dial with a turn and no status: the output still counts.
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 1, Ticks: 1})
	g.settle()
	if l := g.s.panel(1).Level; !l.Muted || l.Value != 5 {
		t.Errorf("level %+v", l)
	}
	want := []string{"dial 0 press: mute exited 2", "dial 1 turn: t up exited 1"}
	if l := g.logs.all(); !slices.Equal(l, want) {
		t.Errorf("logs %q", l)
	}
	g.advance(1500 * time.Millisecond)
	if g.s.panel(0).Warn {
		t.Errorf("still warns")
	}
}

func TestStopEndsTimers(t *testing.T) {
	g := newRig(t, `{"keys": [{"press": ["x"]}], "dials": [{"status": ["now"], "panel": {"kind": "now-playing"}}]}`,
		map[string]func([]string) command.Output{"now": out("playing\nsource=a\ntitle=T\nartist=A\nposition=0\nlength=9")})
	g.e.Start()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	// The failure face, the tick of the track and the error view of the
	// strip.
	if g.clk.Pending() != 3 {
		t.Fatalf("%d timers", g.clk.Pending())
	}
	g.e.Stop()
	g.e.Stop()
	if g.clk.Pending() != 0 {
		t.Errorf("%d timers after Stop", g.clk.Pending())
	}
	draws := g.s.draws
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.clk.Advance(time.Minute)
	if g.s.draws != draws {
		t.Errorf("drew after Stop")
	}
}

func TestStopBeforeStart(t *testing.T) {
	g := newRig(t, `{}`, nil)
	g.e.Stop()
	g.e.Start()
	if g.s.draws != 0 {
		t.Errorf("drew")
	}
}

// The vectors of scripts/golden.ts. The coalescer and Serial cases are
// in package core.

type behaviour struct {
	TurnArgv []struct {
		Template   []string
		Directions config.Directions
		Step       float64
		Ticks      int
		Argv       []string
	}
}

func TestVectors(t *testing.T) {
	var b behaviour
	golden.JSON(t, "vectors/behaviour.json", &b)
	if len(b.TurnArgv) == 0 {
		t.Fatal("no vectors")
	}
	for _, c := range b.TurnArgv {
		if got := TurnVars(c.Directions, c.Step, c.Ticks).Fill(c.Template); !slices.Equal(got, c.Argv) {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

// An id names the key or the dial in the log; with no id, the place does.
func TestIDsNameTheLog(t *testing.T) {
	g := newRig(t, `{"keys": [{"id": "lights", "press": ["bad"]}, {"press": ["bad"]}],
		"dials": [{"id": "vol", "turn": ["bad"], "panel": {"kind": "level", "label": "x"}}]}`,
		map[string]func([]string) command.Output{"bad": func([]string) command.Output { return command.Output{Code: 3} }})
	g.e.Start()
	g.settle()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 1})
	g.settle()
	g.e.Feed(input.Event{Kind: input.DialTurn, Index: 0, Ticks: 1})
	g.settle()
	want := []string{"lights press: bad exited 3", "key 1 press: bad exited 3", "vol turn: bad exited 3"}
	if l := g.logs.all(); !slices.Equal(l, want) {
		t.Errorf("logs %q", l)
	}
}

// A composed press logs one line for each step that failed, with its
// path in the composition.
func TestComposedPressLogsEachFailure(t *testing.T) {
	g := newRig(t, `{"keys": [{"id": "scene", "press": {"all": [["ok"], ["bad", "1"], {"then": [["ok"], ["bad", "2"]]}]}}]}`,
		map[string]func([]string) command.Output{
			"ok":    out(""),
			"bad 1": func([]string) command.Output { return command.Output{Code: 1, Stderr: "one\n"} },
			"bad 2": func([]string) command.Output { return command.Output{Code: 2} },
		})
	g.e.Start()
	g.settle()
	g.e.Feed(input.Event{Kind: input.KeyDown, Index: 0})
	g.settle()
	l := g.logs.all()
	slices.Sort(l)
	if len(l) != 2 || !strings.HasPrefix(l[0], "scene press") || !strings.Contains(l[0], "bad 1 exited 1: one") || !strings.Contains(l[1], "bad 2 exited 2") {
		t.Errorf("logs %q", l)
	}
}
