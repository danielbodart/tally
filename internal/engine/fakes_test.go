package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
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
	answers map[string]func(argv []string) provider.Result
}

func (r *fakeRunner) Run(argv []string) provider.Result {
	cmd := strings.Join(argv, " ")
	r.mu.Lock()
	r.calls = append(r.calls, cmd)
	f := r.answers[cmd]
	if f == nil {
		f = r.answers["*"]
	}
	r.mu.Unlock()
	if f == nil {
		return provider.Result{Code: 127, Stderr: "not found"}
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

// fakeTopics gives the topics "audio" and "player", each as a module,
// and fires them when the test asks. A fire runs the listeners at once,
// with no debounce, as Host.Fire does.
type fakeTopics struct {
	mu    sync.Mutex
	hosts map[string]module.Host
}

func (f *fakeTopics) modules() []module.Module {
	return []module.Module{topicModule{f, config.TopicAudio}, topicModule{f, config.TopicPlayer}}
}

func (f *fakeTopics) fire(name string) {
	f.mu.Lock()
	h := f.hosts[name]
	f.mu.Unlock()
	if h != nil {
		h.Post(func() { h.Fire(name) })
	}
}

type topicModule struct {
	f    *fakeTopics
	name string
}

func (m topicModule) Name() string            { return m.name }
func (m topicModule) Section() module.Section { return module.Section{} }
func (m topicModule) Mount(h module.Host, _ any) func() {
	h.Topic(m.name)
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	if m.f.hosts == nil {
		m.f.hosts = map[string]module.Host{}
	}
	m.f.hosts[m.name] = h
	return nil
}

// fakeFade is a switcher that the test moves.
type fakeFade struct {
	mu     sync.Mutex
	state  provider.FadeState
	states chan provider.FadeStatus
	closed bool
	// manual: a toggle only counts, and the test moves the state.
	manual  bool
	toggles int
	// err is the error of a toggle.
	err error
}

func newFade() *fakeFade {
	return &fakeFade{state: provider.FadeOffline, states: make(chan provider.FadeStatus, 64)}
}

func (f *fakeFade) States() <-chan provider.FadeStatus { return f.states }

func (f *fakeFade) set(s provider.FadeState) { f.send(provider.FadeStatus{State: s}) }

// send sends a status with frames.
func (f *fakeFade) send(s provider.FadeStatus) {
	f.mu.Lock()
	f.state = s.State
	f.mu.Unlock()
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
	if s == provider.FadeOffline {
		return errors.New("atem 10.0.0.227 is offline")
	}
	if s == provider.FadeLive {
		f.set(provider.FadeBlack)
	} else {
		f.set(provider.FadeLive)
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
	art  *fakeArt
}

func newRig(t *testing.T, cfgText string, answers map[string]func([]string) provider.Result, opts ...func(*Deps)) *rig {
	t.Helper()
	cfg, err := config.Parse([]byte(cfgText))
	if err != nil {
		t.Fatal(err)
	}
	g := &rig{s: newSurface(), r: &fakeRunner{answers: answers}, t: &fakeTopics{}, clk: clock.NewFake(t0),
		logs: &logs{}, fade: newFade(), art: newArt()}
	mods, err := module.NewRegistry(append([]module.Module{command.New(command.Options{Run: g.run})}, g.t.modules()...)...)
	if err != nil {
		t.Fatal(err)
	}
	d := Deps{Surface: g.s, Modules: mods, Clock: g.clk, Log: g.logs.log, Art: g.art,
		Fade: func(string) provider.Fade { return g.fade }}
	for _, o := range opts {
		o(&d)
	}
	g.e = New(cfg, d)
	g.r.e = g.e
	t.Cleanup(g.e.Stop)
	return g
}

func (g *rig) settle() { settle(g.e) }

// run is the fake runner as the command module's Run.
func (g *rig) run(argv []string) command.Output {
	r := g.r.Run(argv)
	return command.Output{Code: r.Code, Stdout: r.Stdout, Stderr: r.Stderr}
}

// advance moves the fake time and lets the loop take what fired.
func (g *rig) advance(d time.Duration) {
	g.clk.Advance(d)
	g.settle()
}

func out(stdout string) func([]string) provider.Result {
	return func([]string) provider.Result { return provider.Result{Stdout: stdout} }
}
