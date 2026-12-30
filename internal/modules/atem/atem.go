// Package atem is the ATEM module: the fade to black of Blackmagic ATEM
// switchers, on mix effect 1. It gives:
//
//   - the section "atem": {"switchers": {"<name>": {"host": "<address>"}}}.
//     The name of a switcher names it in the source and the action. It is
//     also its device lane: two commands to one switcher never overlap.
//   - the source "atem", with the name of a switcher as its argument. It
//     can be left out when the section has one switcher. Its state is
//     "offline", "live", "black" or "fading". The field "host" is the
//     address, and "switcher" is what the switcher itself tells:
//     "offline", "live", "black" or "transition". While it is "fading",
//     "to" is "black" or "live", and "progress" is the ring of the fade,
//     0 to 1. A missing switcher is the state "offline": the driver
//     connects again with backoff.
//   - the action "atem.fade", with the name of a switcher as its argument:
//     a fade to black, or back from black. See fadeAction.
//
// The fade state machine is here. A fade shows at once on the action:
// the state "fading". Until the switcher tells that the fade runs, the
// progress laps once in fadeLap. Then it follows the frames of the fade.
// A fade that the switcher's own button starts shows the same, with the
// direction from the state before it. While a fade shows, the state
// emits every frameEvery, so a ring on it moves. When no fade starts
// within fadeWait of the action, the action fails.
package atem

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The names of the module.
const (
	Name   = "atem"
	Source = "atem"
	Fade   = "atem.fade"
)

// The times of the fade state machine.
const (
	// fadeLap is the time of one lap of the progress before the fade
	// starts.
	fadeLap = time.Second
	// fadeWait is the time after the action in which the fade must
	// start.
	fadeWait = time.Second
	// frameEvery is the time between two emits of a fade.
	frameEvery = 40 * time.Millisecond
	// minProgress is the progress at the start of a lap: more than 0, so
	// a ring shows at once.
	minProgress = 0.0001
)

// FadeState is the fade to black of mix effect 1, as the switcher tells
// it.
type FadeState string

const (
	Offline    FadeState = "offline"
	Live       FadeState = "live"
	Black      FadeState = "black"
	Transition FadeState = "transition"
)

// Status is what a switcher tells, with the frames of a fade that runs.
type Status struct {
	State FadeState
	// Remaining is the number of frames left of a fade that runs. Rate is
	// the length of a fade in frames, or 0 when not known.
	Remaining, Rate int
}

// Progress gives the part of a fade that ran, 0 to 1, from the frames.
// ok is false when no fade runs or the rate is not known.
func (s Status) Progress() (p float64, ok bool) {
	if s.State != Transition || s.Rate <= 0 {
		return 0, false
	}
	p = 1 - float64(s.Remaining)/float64(s.Rate)
	return max(0, min(1, p)), true
}

// Conn is the connection to one switcher: the driver. It connects and
// connects again by itself.
type Conn interface {
	// States sends each change of the status: of the state, and of the
	// frames of a fade that runs. It has a value at once: Offline until
	// the first connection. Values that the reader did not take yet
	// merge into the newest, so a reader that comes late can get the
	// first online value first.
	States() <-chan Status
	// Toggle starts an auto fade on mix effect 1, and waits until the
	// switcher has it. Offline, it fails with "atem <host> is offline".
	Toggle(ctx context.Context) error
	// Close disconnects. States closes.
	Close() error
}

// Options are the drivers of the module.
type Options struct {
	// Dial connects to the switcher at host. log writes one line to the
	// log. nil connects to none: each switcher stays offline. Net is the
	// driver on every system.
	Dial func(host string, log func(string)) Conn
}

// Config is the parsed "atem" section.
type Config struct {
	// Switchers are in the order of the file.
	Switchers []Switcher
}

// Switcher is one switcher of the section.
type Switcher struct {
	Name, Host string
}

// New gives the ATEM module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct{ o Options }

func (*mod) Name() string { return Name }

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: []string{Source}, Actions: []string{Fade}}
}

// Moved are the forms of the old ATEM key, and where they went.
var Moved = map[string]string{
	"kind.atem-fade-to-black": `a key with "status": {"source": "atem"} and "press": {"action": "atem.fade"}, ` +
		`and the switcher in the "atem" section; see the README`,
	"key.host": `the "host" of a switcher in the "atem" section: {"switchers": {"studio": {"host": "10.0.0.227"}}}`,
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Moved: Moved, Args: args}
}

// args gives the names of the switchers: the arguments of the source.
func args(parsed any) map[string][]string {
	c, _ := parsed.(Config)
	names := []string{}
	for _, s := range c.Switchers {
		names = append(names, s.Name)
	}
	return map[string][]string{Source: names}
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// check reads the "atem" section.
func check(o *jsonx.Object, _ module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.atem"
	o = jsonx.Obj(o, path, "switchers")
	sw, ok := o.Get("switchers").(*jsonx.Object)
	if !ok || sw.Len() == 0 {
		jsonx.Fail(path+".switchers", `must be an object from a name to a switcher, such as {"studio": {"host": "10.0.0.227"}}`)
	}
	c := Config{}
	for _, name := range sw.Keys() {
		p := path + ".switchers." + name
		if !nameRE.MatchString(name) {
			jsonx.Fail(p, "must be letters, digits, _, . or -, such as \"studio\"")
		}
		so := jsonx.Obj(sw.Get(name), p, "host")
		host := jsonx.Str(so.Get("host"), p+".host")
		if host == "" {
			jsonx.Fail(p+".host", "must be the address of the ATEM")
		}
		c.Switchers = append(c.Switchers, Switcher{Name: name, Host: host})
	}
	return c, nil
}

// Samples are sample states of the source, for `tally render`.
func (*mod) Samples(src string) []module.Sample {
	if src != Source {
		return nil
	}
	at := func(name, sw string, kv ...string) state.State {
		return state.New(name, append([]string{"switcher", sw}, kv...)...)
	}
	return []module.Sample{
		{Name: "live", State: at("live", "live")},
		{Name: "black", State: at("black", "black")},
		{Name: "fading", State: at("fading", "transition", "to", "black", "progress", "0.5")},
		{Name: "offline", State: at("offline", "offline")},
	}
}

func (m *mod) Mount(h module.Host, parsed any) func() {
	mt := m.mount(h, parsed)
	h.Source(Source, source{mt})
	h.Action(Fade, fadeAction{mt})
	return func() {
		for _, sw := range mt.list {
			sw.stopFade("")
			if sw.conn != nil {
				_ = sw.conn.Close()
			}
		}
	}
}

// mount connects to the switchers.
func (m *mod) mount(h module.Host, parsed any) *mounted {
	c, _ := parsed.(Config)
	mt := &mounted{h: h, byName: map[string]*switcher{}}
	for _, s := range c.Switchers {
		sw := &switcher{mt: mt, name: s.Name, host: s.Host, lane: core.NewLane(), st: Status{State: Offline},
			emits: map[int]func(state.State){}, taps: map[int]*tapOutcome{}}
		mt.list = append(mt.list, sw)
		mt.byName[s.Name] = sw
		if m.o.Dial != nil {
			sw.conn = m.o.Dial(s.Host, h.Log)
			states := sw.conn.States()
			// The reader is the module's own goroutine: it does not count
			// as work, only its posts do.
			go func() {
				for st := range states {
					h.Post(func() { sw.status(st) })
				}
			}()
		}
	}
	return mt
}

// mounted is the module on one host.
type mounted struct {
	h      module.Host
	list   []*switcher
	byName map[string]*switcher
}

// lookup gives the switcher of the arguments: the name, or none when
// there is one switcher.
func (mt *mounted) lookup(args []string) (*switcher, error) {
	switch {
	case len(args) == 0 && len(mt.list) == 1:
		return mt.list[0], nil
	case len(args) == 0:
		return nil, errors.New("more than one switcher: give the name of one")
	case len(args) > 1:
		return nil, errors.New("takes one argument, the name of a switcher")
	}
	if s := mt.byName[args[0]]; s != nil {
		return s, nil
	}
	return nil, errors.New("no switcher " + strconv.Quote(args[0]) + " in the \"atem\" section")
}

// switcher is the state machine of one switcher. It is the loop's.
type switcher struct {
	mt         *mounted
	name, host string
	conn       Conn
	// lane is the transport lane: one request at a time on the
	// connection.
	lane *core.Lane
	// st is the last status of the switcher.
	st Status
	// fading is the fade that shows, or nil. gen stops the timers of an
	// old fade.
	fading *fadeRun
	gen    int
	// taps are the outcomes of the fades of the actions that run, by
	// the gen of their fade.
	taps map[int]*tapOutcome
	// emits are the emits of the open sources, by id.
	emits map[int]func(state.State)
	next  int
}

// fadeRun is a fade that shows.
type fadeRun struct {
	gen     int
	toBlack bool
	// started tells that the switcher tells that the fade runs.
	started bool
	// from is the start of the lap: the action, or the start of the fade.
	from time.Time
	// p is the progress from the frames, when known.
	p     float64
	known bool
	tick  clock.Timer
	fail  clock.Timer
}

// tapOutcome is the outcome of the fade of an action: done when the fade
// started or ended, with err when it failed.
type tapOutcome struct {
	done bool
	err  string
}

func (s *switcher) clock() clock.Clock { return s.mt.h.Clock() }

// state gives the state of the source.
func (s *switcher) state() state.State {
	name := string(s.st.State)
	kv := []string{"host", s.host, "switcher", name}
	if f := s.fading; f != nil {
		name = "fading"
		to := "live"
		if f.toBlack {
			to = "black"
		}
		kv = append(kv, "to", to, "progress", strconv.FormatFloat(s.progress(), 'g', -1, 64))
	}
	return state.New(name, kv...)
}

// progress gives the progress of the fade: the frames when known, else
// the lap.
func (s *switcher) progress() float64 {
	f := s.fading
	if f.started && f.known {
		return f.p
	}
	lap := s.clock().Now().Sub(f.from) % fadeLap
	return max(float64(lap)/float64(fadeLap), minProgress)
}

func (s *switcher) emit() {
	st := s.state()
	for id := 0; id < s.next; id++ {
		if e := s.emits[id]; e != nil {
			e(st)
		}
	}
}

// status takes a new status of the switcher. Only a change of the
// state emits: the frames of a fade only change the progress, and the
// ticks of the fade emit it.
func (s *switcher) status(st Status) {
	was := s.st.State
	if st.State == Transition {
		if s.fading == nil {
			s.startFade(was != Black, false)
		}
		f := s.fading
		if !f.started {
			f.started, f.from = true, s.clock().Now()
			if f.fail != nil {
				f.fail.Stop()
				f.fail = nil
			}
			s.settle(f.gen, "")
		}
		f.p, f.known = st.Progress()
	} else if s.fading != nil && (s.fading.started || st.State != was) {
		s.stopFade("")
	}
	s.st = st
	if st.State == was {
		return
	}
	s.emit()
}

// startTap starts the fade of an action: it shows at once. running tells
// that a fade shows already; then the action does nothing.
// An offline switcher fails at once: no fade shows.
func (s *switcher) startTap() (gen int, running, offline bool) {
	if s.fading != nil {
		return 0, true, false
	}
	if s.st.State == Offline {
		return 0, false, true
	}
	s.startFade(s.st.State != Black, true)
	s.emit()
	return s.gen, false, false
}

// armFail makes the fade of an action fail when it does not start
// within fadeWait. It starts when the action has the lanes, so the
// time is the switcher's, not the wait for the lanes.
func (s *switcher) armFail(gen int) {
	f := s.fading
	if f == nil || f.gen != gen || f.started || f.fail != nil {
		return
	}
	f.fail = s.mt.h.After(fadeWait, func() {
		if gen != s.gen {
			return
		}
		s.stopFade("the ATEM " + s.host + " did not start a fade")
		s.emit()
	})
}

// forget drops the outcome of the fade of an action that ended.
func (s *switcher) forget(gen int) { delete(s.taps, gen) }

// startFade starts a fade. After an action, it keeps the outcome of the
// fade for the action; see armFail.
func (s *switcher) startFade(toBlack, tap bool) {
	s.stopFade("")
	g := s.gen
	f := &fadeRun{gen: g, toBlack: toBlack, from: s.clock().Now()}
	s.fading = f
	h := s.mt.h
	var tick func()
	tick = func() {
		if g != s.gen {
			return
		}
		s.emit()
		f.tick = h.After(frameEvery, tick)
	}
	f.tick = h.After(frameEvery, tick)
	if tap {
		s.taps[g] = &tapOutcome{}
	}
}

// stopFade stops the fade that shows; err is why, or "". The caller
// emits.
func (s *switcher) stopFade(err string) {
	if f := s.fading; f != nil {
		s.settle(f.gen, err)
		for _, t := range []clock.Timer{f.tick, f.fail} {
			if t != nil {
				t.Stop()
			}
		}
	}
	s.gen++
	s.fading = nil
}

// settle ends the outcome of the action of fade gen.
func (s *switcher) settle(gen int, err string) {
	if o := s.taps[gen]; o != nil && !o.done {
		o.done, o.err = true, err
	}
}

// toggleFailed takes the failure of the toggle of fade gen.
func (s *switcher) toggleFailed(gen int, err string) {
	if f := s.fading; f != nil && f.gen == gen {
		s.stopFade(err)
		s.emit()
		return
	}
	s.settle(gen, err)
}

// settled tells if the outcome of fade gen is known: the fade started,
// ended, or failed.
func (s *switcher) settled(gen int) bool {
	o := s.taps[gen]
	return o == nil || o.done
}

// failure gives the failure of fade gen, or "", and forgets the
// outcome.
func (s *switcher) failure(gen int) string {
	o := s.taps[gen]
	delete(s.taps, gen)
	if o == nil {
		return ""
	}
	return o.err
}

// source is the "atem" source.
type source struct{ mt *mounted }

func (src source) Open(env core.Env, emit func(state.State)) core.Handle {
	s, err := src.mt.lookup(env.Args)
	if err != nil {
		env.Log(core.SourceRef{Name: Source, Args: env.Args}.String() + ": " + err.Error())
		emit(state.New(string(Offline)))
		return handle{}
	}
	id := s.next
	s.next++
	s.emits[id] = emit
	emit(s.state())
	return handle{close: func() { delete(s.emits, id) }}
}

// handle is an open "atem" source. The switcher tells of its changes by
// itself: a refresh does nothing.
type handle struct{ close func() }

func (h handle) Refresh(done func()) {
	if done != nil {
		done()
	}
}

func (h handle) Close() {
	if h.close != nil {
		h.close()
	}
}

// fadeAction is "atem.fade": a fade to black, or back from black, on
// mix effect 1. The fade shows at once. The action ends when the fade
// starts, or the switcher ended it at once. It fails when the toggle
// fails (offline) or when no fade starts within fadeWait. While a fade
// shows, it does nothing. It takes the switcher's device lane, then the
// lane of its connection.
type fadeAction struct{ mt *mounted }

func (a fadeAction) Do(ctx context.Context, x core.Exec, args []string) core.Result {
	r := core.Result{}
	fail := func(err string) core.Result {
		r.Code, r.Stderr = 1, err
		return r
	}
	s, err := a.mt.lookup(args)
	if err != nil {
		return fail(err.Error())
	}
	if s.conn == nil {
		return fail("atem " + s.host + " is offline")
	}
	h := a.mt.h
	var gen int
	var running, offline bool
	if !onLoop(ctx, h, func(done func()) {
		gen, running, offline = s.startTap()
		done()
	}) {
		return fail(ctx.Err().Error())
	}
	if offline {
		return fail("atem " + s.host + " is offline")
	}
	if running {
		return r
	}
	release, err := core.AcquireBoth(ctx, h.DeviceLane(s.name), s.lane)
	if err == nil {
		h.Post(func() { s.armFail(gen) })
		err = s.conn.Toggle(ctx)
		release()
	}
	if err != nil {
		// The fade ends, and its emit is on the loop before the result.
		msg := err.Error()
		onLoop(ctx, h, func(done func()) {
			s.toggleFailed(gen, msg)
			s.forget(gen)
			h.Post(done)
		})
		return fail(msg)
	}
	ref := core.SourceRef{Name: Source, Args: []string{s.name}}
	if _, err := x.Wait(ctx, ref, func(state.State) bool { return s.settled(gen) }); err != nil {
		h.Post(func() { s.forget(gen) })
		return fail(err.Error())
	}
	var msg string
	onLoop(ctx, h, func(done func()) {
		msg = s.failure(gen)
		done()
	})
	if msg != "" {
		return fail(msg)
	}
	return r
}

// onLoop runs f on the loop and waits until f calls done. It is false
// when ctx ends first: the engine stopped.
func onLoop(ctx context.Context, h module.Host, f func(done func())) bool {
	ch := make(chan struct{})
	h.Post(func() { f(func() { close(ch) }) })
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}
