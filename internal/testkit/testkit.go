// Package testkit holds fakes of the things that the engine uses: the
// deck surface, the topics, the cover cache and the log. Each fake
// writes what it gets to a Tape as text lines, so that a test can
// compare a whole run with a golden file. The fakes of a module's
// drivers are in the module, for example modules/atem/atemtest, so a
// delete of the module leaves testkit whole.
//
// The fakes know only the contract of package module and the method
// sets of the engine's Surface and ArtCache. They do not import the
// engine, so a test outside the engine can use them.
// Every fake is safe for use by many goroutines.
package testkit

import (
	"sort"
	"strconv"
	"sync"

	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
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

// DrawStrip keeps each panel of the frame, as DrawPanel does.
func (s *Surface) DrawStrip(f view.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range f.Panels {
		s.panels[i] = p
		s.panelDraws[i]++
	}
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

// Wrap gives m, and keeps its host, so that Fire can fire the topics of
// m at once, with no debounce.
func (t *Topics) Wrap(m module.Module) module.Module { return wrapped{m, t} }

type wrapped struct {
	module.Module
	t *Topics
}

func (w wrapped) Mount(h module.Host, parsed any) func() {
	w.t.mu.Lock()
	for _, n := range w.Provides().Topics {
		w.t.hosts[n] = h
	}
	w.t.mu.Unlock()
	return w.Module.Mount(h, parsed)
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
