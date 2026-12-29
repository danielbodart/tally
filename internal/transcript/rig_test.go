package transcript

// This file is the adapter: the only file that knows how to build the
// engine and how to give it events. The scripts and the golden files do
// not know the engine. A commit that changes the engine API changes
// this file, and the golden files must stay the same.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/atem/atemtest"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/audio/audiotest"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/camera/cameratest"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/command/commandtest"
	"github.com/danielbodart/tally/internal/modules/display"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/modules/media/mediatest"
	"github.com/danielbodart/tally/internal/testkit"
)

// t0 is the start of the fake clock.
var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// rig is the engine on fakes.
type rig struct {
	t       *testing.T
	e       *engine.Engine
	tape    *testkit.Tape
	surface *testkit.Surface
	runner  *commandtest.Runner
	topics  *testkit.Topics
	clk     *clock.Fake
	media   *mediatest.Media
	player  *mediatest.Player
	screen  *fakeDisplay
	audio   *audiotest.Audio
	dial    *atemtest.Dial
	cameras *cameratest.Cameras
	dongle  *dongle
}

func newRig(t *testing.T, path string) *rig {
	t.Helper()
	tape := &testkit.Tape{}
	clk := clock.NewFake(t0)
	g := &rig{t: t, tape: tape, surface: testkit.NewSurface(tape), runner: commandtest.NewRunner(tape),
		topics: testkit.NewTopics(), clk: clk, media: mediatest.NewMedia(tape),
		player: mediatest.NewPlayer(tape), audio: audiotest.NewAudio(tape), screen: &fakeDisplay{},
		dial: atemtest.NewDial(tape), cameras: cameratest.NewCameras(), dongle: &dongle{}}
	// The order of cli's wiring.
	mods, err := module.NewRegistry(command.New(command.Options{Run: g.runner.Output}),
		atem.New(atem.Options{Dial: g.dial.Dial}), camera.New(camera.Options{Uses: g.cameras}),
		g.topics.Wrap(audio.New(audio.Options{Server: g.audio})), headset.New(headset.Options{Dongle: g.dongle}),
		media.New(media.Options{Media: g.media, Player: g.player}),
		display.New(display.Options{Watcher: g.screen}))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, mods)
	if err != nil {
		t.Fatal(err)
	}
	g.e = engine.New(cfg, engine.Deps{
		Surface: g.surface,
		Modules: mods,
		Art:     testkit.NewArt(tape),
		Clock:   settledClock{Fake: clk, settle: func() { g.e.Settle() }},
		Log:     testkit.Log(tape),
	})
	t.Cleanup(g.e.Stop)
	return g
}

func (g *rig) fadeOf(host string) *atemtest.Fade {
	f := g.dial.Of(host)
	if f == nil {
		g.t.Fatalf("no ATEM %s is open", host)
	}
	return f
}

// take waits until the engine has no work, and gives the lines of the
// step.
func (g *rig) take() []string {
	g.e.Settle()
	g.surface.Take()
	return g.tape.Take()
}

func (g *rig) start() { g.e.Start() }

func (g *rig) feed(k input.Kind, i, ticks int) {
	g.e.Feed(input.Event{Kind: k, Index: i, Ticks: ticks, At: g.clk.Now()})
}

func (g *rig) keyDown(i int)     { g.feed(input.KeyDown, i, 0) }
func (g *rig) keyUp(i int)       { g.feed(input.KeyUp, i, 0) }
func (g *rig) dialDown(i int)    { g.feed(input.DialDown, i, 0) }
func (g *rig) dialUp(i int)      { g.feed(input.DialUp, i, 0) }
func (g *rig) dialTurn(i, n int) { g.feed(input.DialTurn, i, n) }
func (g *rig) stripTap(i int)    { g.feed(input.StripTap, i, 0) }
func (g *rig) fireAudio()        { g.topics.Fire(audio.Topic) }
func (g *rig) firePlayer()       { g.topics.Fire(media.Topic) }

// settledClock is the fake clock that the engine sees. After each timer
// function it waits until the engine has no work. Then the work of a
// timer is done before the next timer fires, also when two timers fall
// due at the same time. Without the settle, the engine works while the
// clock fires the next timer, and the order of the two changes from run
// to run.
type settledClock struct {
	*clock.Fake
	settle func()
}

func (c settledClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	return c.Fake.AfterFunc(d, func() {
		f()
		c.settle()
	})
}

func (g *rig) advance(d time.Duration) {
	// Advance 1 ms at a time, with a settle after each. Every timer of
	// the engine is a whole number of milliseconds, so a timer fires at
	// the end of a slice. The settled clock does the work of each timer
	// before the next timer fires, as with a real clock. Then the clock
	// gives the same times in each run.
	const slice = time.Millisecond
	for d > 0 {
		s := min(d, slice)
		g.clk.Advance(s)
		g.e.Settle()
		d -= s
	}
}

func (g *rig) headset(s headset.State)     { g.dongle.Set(s) }
func (g *rig) recording(r audio.Recording) { g.audio.SetRecording(r) }
func (g *rig) inputs(in audio.Inputs)      { g.audio.SetInputs(in) }

// fakeDisplay is the driver of the display module: the script sets the
// power. It writes nothing to the tape.
type fakeDisplay struct {
	mu   sync.Mutex
	tell func(display.Power)
}

// Watch keeps tell. The module watches once, at its mount.
func (d *fakeDisplay) Watch(_ context.Context, tell func(display.Power)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tell = tell
}

// Set tells a power from the caller's goroutine: the module posts it
// before Set returns, so the settle of the step waits for it.
func (d *fakeDisplay) Set(p display.Power) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tell != nil {
		d.tell(p)
	}
}

func (g *rig) display(off bool) {
	if off {
		g.screen.Set(display.Off)
	} else {
		g.screen.Set(display.On)
	}
}
func (g *rig) camera(dev string, u camera.Use)    { g.cameras.Set(dev, u) }
func (g *rig) setFade(host string, s atem.Status) { g.fadeOf(host).Set(s) }
func (g *rig) failFade(host, msg string)          { g.fadeOf(host).Fail(msg) }

func (g *rig) answer(cmd string, r command.Output) { g.runner.Answer(cmd, r) }
func (g *rig) setMedia(t media.Track, ok bool)     { g.media.Set(t, ok) }
func (g *rig) setPlayer(bus, status string)        { g.player.Set(bus, status) }

// dongle is a fake headset dongle: the driver of the headset module.
// Set tells the module a state at once, on the test's goroutine, so a
// settle after it sees the state. A state before the module watches
// comes at the start of the watch. It writes nothing to the tape.
type dongle struct {
	mu      sync.Mutex
	tell    func(headset.State)
	has     bool
	last    headset.State
	chatMix bool
}

func (d *dongle) Watch(_ context.Context, chatMix bool, tell func(headset.State)) {
	d.mu.Lock()
	d.tell, d.chatMix = tell, chatMix
	has, last := d.has, d.last
	d.mu.Unlock()
	if has {
		tell(last)
	}
}

// Set tells the module s.
func (d *dongle) Set(s headset.State) {
	d.mu.Lock()
	d.has, d.last = true, s
	tell := d.tell
	d.mu.Unlock()
	if tell != nil {
		tell(s)
	}
}
