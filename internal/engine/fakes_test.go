package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	audiomod "github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/camera/cameratest"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/testkit"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// fakeSurface keeps the last view of each key and panel.
type fakeSurface struct {
	mu         sync.Mutex
	keys       map[int]view.Key
	panels     map[int]view.Panel
	draws      int
	keyDraws   map[int]int
	layout     theme.Layout
	layouts    int
	brightness int
	asleep     bool
	frame      view.Frame
	frames     int
}

func newSurface() *fakeSurface {
	return &fakeSurface{keys: map[int]view.Key{}, panels: map[int]view.Panel{}, keyDraws: map[int]int{}}
}

func (s *fakeSurface) DrawKey(i int, k view.Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[i] = k
	s.draws++
	s.keyDraws[i]++
}

func (s *fakeSurface) DrawPanel(i int, p view.Panel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.panels[i] = p
	s.draws++
}

// DrawStrip keeps the frame, and each of its panels as a draw.
func (s *fakeSurface) DrawStrip(f view.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frame = f
	s.frames++
	for i, p := range f.Panels {
		s.panels[i] = p
		s.draws++
	}
}

// lastFrame gives the newest frame of DrawStrip, and the count of frames.
func (s *fakeSurface) lastFrame() (view.Frame, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame, s.frames
}

func (s *fakeSurface) SetLayout(l theme.Layout) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.layout != l {
		s.layouts++
	}
	s.layout = l
}

func (s *fakeSurface) SetBrightness(p int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.brightness = p
}

func (s *fakeSurface) SetAsleep(a bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asleep = a
}

func (s *fakeSurface) sleeping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asleep
}

func (s *fakeSurface) look() (theme.Layout, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.layout, s.brightness
}

func (s *fakeSurface) key(i int) (view.Key, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.keys[i]
	return k, ok
}

func (s *fakeSurface) panel(i int) view.Panel {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.panels[i]
}

// fakeRunner answers commands by their argv joined with spaces. An
// unknown command gives code 127 and "not found", as the TS test runner.
// A handler may block: it calls hold, which counts as parked.
type fakeRunner struct {
	mu      sync.Mutex
	e       *Engine
	calls   []string
	answers map[string]func(argv []string) command.Output
}

func (r *fakeRunner) Run(argv []string) command.Output {
	cmd := strings.Join(argv, " ")
	r.mu.Lock()
	r.calls = append(r.calls, cmd)
	f := r.answers[cmd]
	if f == nil {
		f = r.answers["*"]
	}
	r.mu.Unlock()
	if f == nil {
		return command.Output{Code: 127, Stderr: "not found"}
	}
	return f(argv)
}

func (r *fakeRunner) took() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// hold waits for a release, and tells the engine that this goroutine is
// held by the test, so settle does not wait for it. release takes the
// count back.
func (r *fakeRunner) hold(release <-chan struct{}) {
	r.e.mu.Lock()
	r.e.parked++
	r.e.quiet.Broadcast()
	r.e.mu.Unlock()
	<-release
}

// settle waits until the engine has no work but what the test holds.
// It waits for a state, not for a time.
func settle(e *Engine) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.busy != e.parked {
		e.quiet.Wait()
	}
}

// waitParked waits until n commands are held.
func waitParked(e *Engine, n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.parked < n {
		e.quiet.Wait()
	}
}

// release lets one held command go. The count goes first, so a settle
// after it waits for the command to end.
func release(e *Engine, ch chan struct{}) {
	e.mu.Lock()
	e.parked--
	e.mu.Unlock()
	ch <- struct{}{}
}

// fakeTopics fires a topic when the test asks: the audio module's, or
// another module's, such as "media". A fire runs the listeners at once,
// through the engine's host, with no debounce, as Host.Fire does.
type fakeTopics struct {
	mu sync.Mutex
	e  *Engine
}

func (f *fakeTopics) fire(name string) {
	f.mu.Lock()
	e := f.e
	f.mu.Unlock()
	if e != nil {
		h := host{e}
		h.Post(func() { h.Fire(name) })
	}
}

// fakeFade is a switcher that the test moves: the Conn of the atem
// module.
type fakeFade struct {
	mu     sync.Mutex
	state  atem.FadeState
	states chan atem.Status
	closed bool
	// manual: a toggle only counts, and the test moves the state.
	manual  bool
	toggles int
	// err is the error of a toggle.
	err error
}

func newFade() *fakeFade {
	return &fakeFade{state: atem.Offline, states: make(chan atem.Status)}
}

func (f *fakeFade) States() <-chan atem.Status { return f.states }

func (f *fakeFade) set(s atem.FadeState) { f.send(atem.Status{State: s}) }

// send sends a status with frames, and waits until the module took it:
// the channel has no buffer, and send sends the status two times, so
// the reader posted the first before it takes the second. The second
// changes nothing, as a status that the switcher sends again.
func (f *fakeFade) send(s atem.Status) {
	f.mu.Lock()
	f.state = s.State
	f.mu.Unlock()
	f.states <- s
	f.states <- s
}

func (f *fakeFade) Toggle(context.Context) error {
	f.mu.Lock()
	s := f.state
	manual, err := f.manual, f.err
	f.toggles++
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if manual {
		return nil
	}
	if s == atem.Offline {
		return errors.New("atem 10.0.0.227 is offline")
	}
	if s == atem.Live {
		f.set(atem.Black)
	} else {
		f.set(atem.Live)
	}
	return nil
}

func (f *fakeFade) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.states)
	}
	return nil
}

// fakeArt is a cover cache that the test answers.
type fakeArt struct {
	mu      sync.Mutex
	covers  map[string]string
	waiting map[string][]func(string)
	gets    []string
}

func newArt() *fakeArt {
	return &fakeArt{covers: map[string]string{}, waiting: map[string][]func(string){}}
}

func (a *fakeArt) Peek(url string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.covers[url]
	return c, ok && c != ""
}

func (a *fakeArt) Get(url string, done func(string)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.gets = append(a.gets, url)
	a.waiting[url] = append(a.waiting[url], done)
}

func (a *fakeArt) resolve(url, uri string) {
	a.mu.Lock()
	a.covers[url] = uri
	w := a.waiting[url]
	delete(a.waiting, url)
	a.mu.Unlock()
	for _, f := range w {
		f(uri)
	}
}

// logs keeps the log lines.
type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) log(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, s)
}

func (l *logs) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// rig is an engine with fakes.
type rig struct {
	e    *Engine
	s    *fakeSurface
	r    *fakeRunner
	t    *fakeTopics
	clk  *clock.Fake
	logs *logs
	fade *fakeFade
	// uses is the use of the cameras: the test sets it.
	uses *cameratest.Cameras
	art  *fakeArt
	// media is the player that the media module reads.
	media *fakeMedia
	// screen gives the source "display" for the sleep.
	screen *fakeScreen
	// sound is the sound server of the audio module, or nil.
	sound *audio
	// dongle is the driver of the headset module.
	dongle *dongle
}

// rigSetup is what a test can change before the engine is made: the deps,
// and the sound server of the audio module. Without Modules, the rig
// gives the command, atem, camera, audio, headset, media and display
// modules.
type rigSetup struct {
	*Deps
	// Audio is the sound server of the audio module. nil is none.
	Audio *audio
	// Player is the player control of the media module. nil is none.
	Player media.Player
}

// v2 puts "version": 2 first in a config text, so a test gives only
// what it tests.
func v2(text string) string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, `{"version"`) {
		return t
	}
	if strings.TrimSpace(strings.TrimPrefix(t, "{")) == "}" {
		return `{"version": 2}`
	}
	return `{"version": 2, ` + strings.TrimPrefix(t, "{")
}

func newRig(t *testing.T, cfgText string, answers map[string]func([]string) command.Output, opts ...func(*rigSetup)) *rig {
	t.Helper()
	g := &rig{s: newSurface(), r: &fakeRunner{answers: answers}, t: &fakeTopics{}, clk: clock.NewFake(t0),
		logs: &logs{}, fade: newFade(), uses: cameratest.NewCameras(), art: newArt(), media: &fakeMedia{}, screen: &fakeScreen{},
		dongle: &dongle{}}
	// The engine sees a settled clock, so the loop does the work of each
	// timer before the next timer fires.
	d := Deps{Surface: g.s, Clock: testkit.SettledClock{Fake: g.clk, Settle: g.settle}, Log: g.logs.log, Art: g.art}
	st := rigSetup{Deps: &d}
	for _, o := range opts {
		o(&st)
	}
	g.sound = st.Audio
	if d.Modules == nil {
		var srv audiomod.Server
		if st.Audio != nil {
			srv = st.Audio
		}
		mods, err := module.NewRegistry(command.New(command.Options{Run: g.run}),
			atem.New(atem.Options{Dial: func(string, func(string)) atem.Conn { return g.fade }}),
			camera.New(camera.Options{Uses: g.uses}), audiomod.New(audiomod.Options{Server: srv}),
			headset.New(headset.Options{Dongle: g.dongle}), media.New(media.Options{Media: g.media, Player: st.Player}), screenModule{g.screen})
		if err != nil {
			t.Fatal(err)
		}
		d.Modules = mods
	}
	cfg, err := config.Parse([]byte(v2(cfgText)), d.Modules)
	if err != nil {
		t.Fatal(err)
	}
	g.e = New(cfg, d)
	g.r.e = g.e
	g.t.mu.Lock()
	g.t.e = g.e
	g.t.mu.Unlock()
	t.Cleanup(g.e.Stop)
	return g
}

func (g *rig) settle() { settle(g.e) }

// run is the fake runner as the command module's Run.
func (g *rig) run(argv []string) command.Output { return g.r.Run(argv) }

// advance moves the fake time and lets the loop take what fired, one
// timer after the other: the loop reads the time and starts new timers.
func (g *rig) advance(d time.Duration) {
	g.clk.AdvanceEach(d, g.settle)
	g.settle()
}

func out(stdout string) func([]string) command.Output {
	return func([]string) command.Output { return command.Output{Stdout: stdout} }
}

// sleepOnDisplay is the "sleep" of a test config: the deck sleeps while
// the fake source "display" is "off".
const sleepOnDisplay = `"sleep": {"source": "display", "state": "off"}`

// fakeScreen is a module with the source "display", as the display
// module gives it: the test sets its state. The engine knows no display;
// the sleep of the config names the source.
type fakeScreen struct {
	mu sync.Mutex
	h  module.Host
	// emits are the emits of the opens. The loop owns them.
	emits []func(state.State)
}

// set emits a state of the source, on the loop.
func (f *fakeScreen) set(name string) {
	f.mu.Lock()
	h := f.h
	f.mu.Unlock()
	if h == nil {
		return
	}
	h.Post(func() {
		for _, e := range f.emits {
			e(state.New(name))
		}
	})
}

func (f *fakeScreen) Open(_ core.Env, emit func(state.State)) core.Handle {
	f.emits = append(f.emits, emit)
	return f
}

func (f *fakeScreen) Refresh(done func()) {
	if done != nil {
		done()
	}
}

func (f *fakeScreen) Close() {}

type screenModule struct{ f *fakeScreen }

func (screenModule) Name() string            { return "screen" }
func (screenModule) Section() module.Section { return module.Section{} }
func (screenModule) Provides() module.Provides {
	return module.Provides{Sources: []string{"display"}}
}

func (m screenModule) Mount(h module.Host, _ any) func() {
	m.f.mu.Lock()
	m.f.h = h
	m.f.mu.Unlock()
	h.Source("display", m.f)
	return nil
}

// fakeMedia is the player of the media module: the test sets the track.
type fakeMedia struct {
	mu    sync.Mutex
	track media.Track
	ok    bool
}

// Changes never sends: the test fires the media topic. The channel
// closes when ctx ends, as the driver's: else the reader of the module
// lives on, and keeps the engine.
func (m *fakeMedia) Changes(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}
func (m *fakeMedia) Now(context.Context) (media.Track, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.track, m.ok, nil
}

func (m *fakeMedia) set(t media.Track) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.track, m.ok = t, true
}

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
