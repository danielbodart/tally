package cli

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/display"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/platform"
	"github.com/danielbodart/tally/internal/streamdeck"
	"github.com/danielbodart/tally/internal/surface"
	"github.com/danielbodart/tally/internal/testkit"
)

// seen is what the fake providers of a whole daemon saw, as lines: the
// pumps that started, the commands that ran, the deck calls.
type seen struct {
	mu  sync.Mutex
	all map[string]bool
	c   chan string
}

func newSeen() *seen { return &seen{all: map[string]bool{}, c: make(chan string, 4096)} }

func (s *seen) add(line string) {
	s.mu.Lock()
	s.all[line] = true
	s.mu.Unlock()
	select {
	case s.c <- line:
	default:
	}
}

func (s *seen) has(line string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all[line]
}

// wait waits until every line of want was seen.
func (s *seen) wait(t *testing.T, want ...string) {
	t.Helper()
	for {
		var missing []string
		for _, w := range want {
			if !s.has(w) {
				missing = append(missing, w)
			}
		}
		if len(missing) == 0 {
			return
		}
		select {
		case <-s.c:
		case <-time.After(10 * time.Second):
			t.Fatalf("never seen: %q", missing)
		}
	}
}

// pumps are the provider streams that the daemon can start.
var pumps = []string{"pump display", "pump headset chatmix=true", "pump headset chatmix=false", "pump recorders",
	"pump sources", "pump camera ATEM Mini Pro", "pump audio", "pump media", "pump follow", "fade open 10.0.0.227"}

// stream is a fake provider stream: it writes "pump <name>" when it
// starts, and its channel closes when ctx ends.
func stream[T any](s *seen, ctx context.Context, name string) <-chan T {
	s.add("pump " + name)
	ch := make(chan T)
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}

// fakeDisplay is the display module's driver: it tells no power.
type fakeDisplay struct{ s *seen }

func (d fakeDisplay) Watch(ctx context.Context, _ func(display.Power)) {
	stream[struct{}](d.s, ctx, "display")
}

// fakeDongle is the headset module's driver: it tells no state.
type fakeDongle struct{ s *seen }

func (d fakeDongle) Watch(ctx context.Context, chatMix bool, _ func(headset.State)) {
	stream[struct{}](d.s, ctx, "headset chatmix="+strconv.FormatBool(chatMix))
}

type fakeCameras struct{ s *seen }

func (c fakeCameras) Changes(ctx context.Context, dev string) <-chan camera.Use {
	return stream[camera.Use](c.s, ctx, "camera "+dev)
}

// fakeAudio is the sound server of the audio module: each watch tells
// that it started.
type fakeAudio struct {
	*testkit.Audio
	s *seen
}

func (a fakeAudio) Changes(context.Context, func())                  { a.s.add("pump audio") }
func (a fakeAudio) Recording(context.Context, func(audio.Recording)) { a.s.add("pump recorders") }
func (a fakeAudio) Inputs(context.Context, func(audio.Inputs))       { a.s.add("pump sources") }

type fakeFollower struct{ s *seen }

func (f fakeFollower) Lines(ctx context.Context, argv []string) <-chan struct{} {
	return stream[struct{}](f.s, ctx, "follow")
}

// fakeMedia is the testkit Media, and it tells when the media module
// follows it.
type fakeMedia struct {
	*testkit.Media
	s *seen
}

func (m fakeMedia) Changes(ctx context.Context) <-chan struct{} {
	return stream[struct{}](m.s, ctx, "media")
}

// seenRunner is the testkit Runner, and it tells each command.
type seenRunner struct {
	*testkit.Runner
	s *seen
}

func (r seenRunner) output(argv []string) command.Output {
	res := r.Runner.Output(argv)
	r.s.add("run " + core.Show(argv))
	return res
}

// drawDeck is a fake Stream Deck + that tells which keys and strip
// segments it got.
type drawDeck struct {
	s      *seen
	events chan streamdeck.Event
	once   sync.Once
}

func (d *drawDeck) Info() streamdeck.Info {
	return streamdeck.Info{Model: streamdeck.Plus(), Path: "/dev/hidraw9", Serial: "S"}
}
func (d *drawDeck) Events() <-chan streamdeck.Event { return d.events }
func (d *drawDeck) Err() error                      { return nil }
func (d *drawDeck) SetKeyJPEG(i int, _ []byte) error {
	d.s.add("draw key " + strconv.Itoa(i))
	return nil
}
func (d *drawDeck) SetStripJPEG(r image.Rectangle, _ []byte) error {
	d.s.add("draw panel " + strconv.Itoa(r.Min.X/200))
	return nil
}
func (d *drawDeck) SetBrightness(p int) error { d.s.add("brightness " + strconv.Itoa(p)); return nil }
func (d *drawDeck) Clear() error              { d.s.add("clear"); return nil }
func (d *drawDeck) Close() error {
	d.once.Do(func() { d.s.add("close") })
	return nil
}

type drawOpener struct{ d *drawDeck }

func (o drawOpener) List() ([]streamdeck.Info, error)  { return []streamdeck.Info{o.d.Info()}, nil }
func (o drawOpener) Open(string) (surface.Deck, error) { return o.d, nil }

// fakeCommands gives the command module's parts as fakes.
func fakeCommands(s *seen, runner *testkit.Runner) command.Options {
	return command.Options{Run: seenRunner{runner, s}.output, Lines: fakeFollower{s}.Lines}
}

// fullPlatform gives a platform.Set with a fake in every field.
func fullPlatform(s *seen) platform.Set {
	tape := &testkit.Tape{}
	player := testkit.NewPlayer(tape)
	return platform.Set{
		Audio: audio.Options{Server: fakeAudio{testkit.NewAudio(tape), s}},
		Media: media.Options{Media: fakeMedia{testkit.NewMedia(tape), s}, Player: player},
		Atem: atem.Options{Dial: func(host string, _ func(string)) atem.Conn {
			s.add("fade open " + host)
			return testkit.NewFade(host, tape)
		}},
		Camera:  camera.Options{Uses: fakeCameras{s}},
		Decks:   drawOpener{&drawDeck{s: s, events: make(chan streamdeck.Event)}},
		Display: display.Options{Watcher: fakeDisplay{s}},
		Headset: headset.Options{Dongle: fakeDongle{s}},
		Close:   func() { s.add("platform close") },
	}
}

// runDaemon runs the daemon on a config with every provider faked. It
// waits for the lines of want, and then stops the daemon with SIGTERM.
func runDaemon(t *testing.T, config string, answers map[string]string, want ...string) *seen {
	t.Helper()
	f := newFixture(t)
	s := newSeen()
	runner := testkit.NewRunner(&testkit.Tape{})
	for cmd, out := range answers {
		runner.Answer(cmd, command.Output{Stdout: out})
	}
	f.env.platform = func(func(string)) platform.Set { return fullPlatform(s) }
	f.env.commands = fakeCommands(s, runner)
	code := make(chan int)
	go func() { code <- f.run("--config", config) }()
	s.wait(t, want...)
	f.sigs <- syscall.SIGTERM
	if c := <-code; c != 0 {
		t.Errorf("code %d; log:\n%s", c, f.stderr.text())
	}
	s.wait(t, "clear", "close", "platform close")
	return s
}

// The whole daemon on Dan's desk: the first draws reach every key and
// panel, each status runs, and each provider that the config uses
// starts.
func TestDaemonColdStartOnTheDesk(t *testing.T) {
	answers := map[string]string{
		"/run/current-system/sw/bin/deck-audio source status": "live\nlevel=88\n",
		"/run/current-system/sw/bin/deck-audio sink status":   "live\nlevel=100\n",
		"/run/current-system/sw/bin/audio-mix status":         "position=0\n",
		"/run/current-system/sw/bin/deck-output-status":       "Arctis Nova 3X live\n",
		"/run/current-system/sw/bin/studio video status":      "off\n",
	}
	want := []string{"brightness 50"}
	for i := range 8 {
		want = append(want, "draw key "+strconv.Itoa(i))
	}
	for i := range 4 {
		want = append(want, "draw panel "+strconv.Itoa(i))
	}
	for cmd := range answers {
		want = append(want, "run "+cmd)
	}
	used := []string{"pump display", "pump headset chatmix=true", "pump recorders", "pump sources",
		"pump camera ATEM Mini Pro", "pump audio", "pump media", "fade open 10.0.0.227"}
	s := runDaemon(t, example, answers, append(want, used...)...)
	for _, p := range pumps {
		if !slices.Contains(used, p) && s.has(p) {
			t.Errorf("%s started, but the desk does not use it", p)
		}
	}
}

// A config with one plain key starts no provider that it does not use:
// with no "sleep", not the display either. So a deck with no desktop
// (the AV deck) never connects to a session bus.
func TestDaemonStartsOnlyWhatTheConfigUses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.json")
	if err := os.WriteFile(path, []byte(`{"version": 2, "keys": [{"label": "A", "press": ["a"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := runDaemon(t, path, nil, "draw key 0", "draw panel 3")
	var started []string
	for _, p := range pumps {
		if s.has(p) {
			started = append(started, p)
		}
	}
	if len(started) > 0 {
		t.Errorf("started with a plain key: %s", strings.Join(started, ", "))
	}
}

// The camera's overlay gives a whole face while its key is held, so it
// comes before the audio module's overlays in the wiring: they go on top.
// The headset's faces of the mic key win over the audio module's, so it
// comes after it.
func TestOverlayOrder(t *testing.T) {
	mods, err := modules(command.Options{}, platform.Set{})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]int{}
	for i, m := range mods.Modules() {
		at[m.Name()] = i
	}
	if at["camera"] > at["audio"] || at["audio"] > at["headset"] {
		t.Errorf("the order of the wiring: %v", at)
	}
}
