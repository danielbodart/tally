// Package testkit holds fakes of the things that the engine uses: the
// deck surface, the command runner, the topics, the ATEM fade, the
// media player, the mute of the input, the cover cache and the log.
// Each fake writes what it gets to a Tape as text lines, so that a test
// can compare a whole run with a golden file.
//
// The fakes know only the interfaces of package provider, the contract
// of package module and the method sets of the engine's Surface and
// ArtCache. They do not import the engine, so a test outside the engine
// can use them.
// Every fake is safe for use by many goroutines.
package testkit

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"sync"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// Tape keeps the lines that the fakes write. Take gives the lines since
// the last Take, sorted: the fakes run in many goroutines, so the order
// of lines in one step is not fixed.
type Tape struct {
	mu    sync.Mutex
	lines []string
}

// Write adds one line.
func (t *Tape) Write(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, line)
}

// Take gives the lines since the last Take, sorted, and forgets them.
func (t *Tape) Take() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.lines
	t.lines = nil
	sort.Strings(out)
	return out
}

// Surface is a fake deck surface. It keeps the newest view of each key
// and panel and counts the draws since the last Take. The order of draws
// of one slot in one step can change from run to run, so Take gives only
// the newest view and the count.
type Surface struct {
	mu         sync.Mutex
	keys       map[int]view.Key
	panels     map[int]view.Panel
	keyDraws   map[int]int
	panelDraws map[int]int
	tape       *Tape
}

// NewSurface gives a Surface that writes its deck calls to tape.
func NewSurface(tape *Tape) *Surface {
	return &Surface{keys: map[int]view.Key{}, panels: map[int]view.Panel{},
		keyDraws: map[int]int{}, panelDraws: map[int]int{}, tape: tape}
}

func (s *Surface) DrawKey(i int, k view.Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[i] = k
	s.keyDraws[i]++
}

func (s *Surface) DrawPanel(i int, p view.Panel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.panels[i] = p
	s.panelDraws[i]++
}

func (s *Surface) SetLayout(theme.Layout) { s.tape.Write("deck layout") }

func (s *Surface) SetBrightness(p int) { s.tape.Write("deck brightness " + strconv.Itoa(p)) }

func (s *Surface) SetAsleep(a bool) {
	if a {
		s.tape.Write("deck asleep")
	} else {
		s.tape.Write("deck awake")
	}
}

// Key gives the newest view of a key.
func (s *Surface) Key(i int) (view.Key, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.keys[i]
	return k, ok
}

// Panel gives the newest view of a panel.
func (s *Surface) Panel(i int) (view.Panel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.panels[i]
	return p, ok
}

// Take writes one line to the tape for each slot drawn since the last
// Take: its newest view, and the count when it is more than one.
func (s *Surface) Take() {
	s.mu.Lock()
	defer s.mu.Unlock()
	times := func(n int) string {
		if n == 1 {
			return ""
		}
		return " (x" + strconv.Itoa(n) + ")"
	}
	for i, n := range s.keyDraws {
		s.tape.Write("key " + strconv.Itoa(i) + times(n) + ": " + KeyText(s.keys[i]))
	}
	for i, n := range s.panelDraws {
		s.tape.Write("panel " + strconv.Itoa(i) + times(n) + ": " + PanelText(s.panels[i]))
	}
	s.keyDraws, s.panelDraws = map[int]int{}, map[int]int{}
}

// Runner is a fake command runner. It answers a command by its argv as
// core.Show gives it. An unknown command gives code 127 and "not
// found", as a command that cannot start.
type Runner struct {
	mu      sync.Mutex
	answers map[string]command.Output
	tape    *Tape
}

// NewRunner gives a Runner that writes "run <argv>" to tape.
func NewRunner(tape *Tape) *Runner {
	return &Runner{answers: map[string]command.Output{}, tape: tape}
}

// Answer sets the result of a command, as core.Show gives it.
func (r *Runner) Answer(cmd string, res command.Output) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[cmd] = res
}

// Output runs a command, for the command module.
func (r *Runner) Output(argv []string) command.Output {
	cmd := core.Show(argv)
	r.tape.Write("run " + cmd)
	r.mu.Lock()
	defer r.mu.Unlock()
	res, ok := r.answers[cmd]
	if !ok {
		return command.Output{Code: 127, Stderr: "not found"}
	}
	return res
}

// Topics gives fake topics, each as a module with the topic's name. The
// test fires them, and also the topics of other modules, such as
// "media", through the host of a mounted fake. A fire runs the listeners at once, with no debounce,
// as module.Host.Fire does. A topic that the config does not use is not
// mounted, and its fire does nothing.
type Topics struct {
	mu    sync.Mutex
	names []string
	hosts map[string]module.Host
}

// NewTopics gives fake topics with these names.
func NewTopics(names ...string) *Topics {
	return &Topics{names: names, hosts: map[string]module.Host{}}
}

// Modules gives one module for each topic.
func (t *Topics) Modules() []module.Module {
	out := make([]module.Module, len(t.names))
	for i, n := range t.names {
		out[i] = topicModule{t, n}
	}
	return out
}

// Fire runs the listeners of a topic, on the engine's loop.
func (t *Topics) Fire(name string) {
	t.mu.Lock()
	h := t.hosts[name]
	if h == nil {
		for _, o := range t.hosts {
			h = o
		}
	}
	t.mu.Unlock()
	if h != nil {
		h.Post(func() { h.Fire(name) })
	}
}

type topicModule struct {
	t    *Topics
	name string
}

func (m topicModule) Name() string            { return m.name }
func (m topicModule) Section() module.Section { return module.Section{} }
func (m topicModule) Provides() module.Provides {
	return module.Provides{Topics: []string{m.name}}
}

func (m topicModule) Mount(h module.Host, _ any) func() {
	h.Topic(m.name)
	m.t.mu.Lock()
	defer m.t.mu.Unlock()
	m.t.hosts[m.name] = h
	return nil
}

// Fade is a fake ATEM fade to black. A toggle only writes to the tape;
// the test moves the state with Set.
type Fade struct {
	mu     sync.Mutex
	host   string
	states chan provider.FadeStatus
	closed bool
	err    error
	tape   *Tape
}

// NewFade gives the Fade of one host.
func NewFade(host string, tape *Tape) *Fade {
	return &Fade{host: host, states: make(chan provider.FadeStatus), tape: tape}
}

func (f *Fade) States() <-chan provider.FadeStatus { return f.states }

// Set sends a status to the reader of States, and waits until the
// reader took it. The channel has no buffer, and Set sends the status
// two times: the reader takes the second one only after it acted on the
// first. A status that is the same as the one before must change
// nothing, as the real ATEM can send it too.
func (f *Fade) Set(s provider.FadeStatus) {
	f.states <- s
	f.states <- s
}

// Fail makes each toggle fail with msg, or succeed again with "".
func (f *Fade) Fail(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = nil
	if msg != "" {
		f.err = errors.New(msg)
	}
}

func (f *Fade) Toggle(context.Context) error {
	f.tape.Write("fade toggle " + f.host)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *Fade) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.states)
	}
	return nil
}

// Media is a fake media provider: the track that the test sets.
type Media struct {
	mu    sync.Mutex
	track media.Track
	ok    bool
	tape  *Tape
}

// NewMedia gives a Media with no player.
func NewMedia(tape *Tape) *Media { return &Media{tape: tape} }

// Set sets the track, or no player with ok false.
func (m *Media) Set(t media.Track, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.track, m.ok = t, ok
}

// Changes never sends: the test fires the media topic.
func (m *Media) Changes(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}

func (m *Media) Now(context.Context) (media.Track, bool, error) {
	m.tape.Write("media now")
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.track, m.ok, nil
}

// Player is a fake player control. A pause or a play changes the status
// that Active gives.
type Player struct {
	mu     sync.Mutex
	bus    string
	status string
	tape   *Tape
}

// NewPlayer gives a Player with no active player.
func NewPlayer(tape *Tape) *Player { return &Player{tape: tape} }

// Set sets the active player, or none with bus "".
func (p *Player) Set(bus, status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bus, p.status = bus, status
}

func (p *Player) Active(context.Context) (string, string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bus, p.status, p.bus != "", nil
}

func (p *Player) Pause(_ context.Context, bus string) error {
	p.tape.Write("player pause " + bus)
	p.mu.Lock()
	defer p.mu.Unlock()
	if bus == p.bus {
		p.status = "Paused"
	}
	return nil
}

func (p *Player) Play(_ context.Context, bus string) error {
	p.tape.Write("player play " + bus)
	p.mu.Lock()
	defer p.mu.Unlock()
	if bus == p.bus {
		p.status = "Playing"
	}
	return nil
}

// Mute is a fake mute of the default input.
type Mute struct{ tape *Tape }

// NewMute gives a Mute that writes "mute input <bool>" to tape.
func NewMute(tape *Tape) *Mute { return &Mute{tape: tape} }

func (m *Mute) SetSourceMute(_ context.Context, muted bool) error {
	m.tape.Write("mute input " + strconv.FormatBool(muted))
	return nil
}

// Art is a fake cover cache. A Get gives the cover at once, as
// "cover:<url>".
type Art struct {
	mu     sync.Mutex
	covers map[string]string
	tape   *Tape
}

// NewArt gives an empty Art.
func NewArt(tape *Tape) *Art { return &Art{covers: map[string]string{}, tape: tape} }

func (a *Art) Peek(url string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.covers[url]
	return c, ok
}

func (a *Art) Get(url string, done func(string)) {
	a.tape.Write("art get " + url)
	a.mu.Lock()
	uri := "cover:" + url
	a.covers[url] = uri
	a.mu.Unlock()
	done(uri)
}

// Log gives a log function that writes "log <line>" to tape.
func Log(tape *Tape) func(string) {
	return func(s string) { tape.Write("log " + s) }
}
