package atem

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// fakeConn is a switcher that the test moves.
type fakeConn struct {
	host   string
	states chan Status
	// toggled gets the host at each toggle.
	toggled chan string
	mu      sync.Mutex
	// gate, when set, holds each toggle until it closes. The held toggle
	// is parked, as a held command, so that Settle does not wait for it.
	gate chan struct{}
	park func() (unpark func())
	// fade is the status that a toggle sends, when set.
	fade *Status
	err  error
	once sync.Once
}

func newConn(host string) *fakeConn {
	return &fakeConn{host: host, states: make(chan Status), toggled: make(chan string, 16)}
}

// send sends a status, and waits until the module took it: the channel
// has no buffer, and the second send waits until the reader posted the
// first. The second changes nothing.
func (c *fakeConn) send(s Status) {
	c.states <- s
	c.states <- s
}

func (c *fakeConn) States() <-chan Status { return c.states }

func (c *fakeConn) Toggle(ctx context.Context) error {
	c.toggled <- c.host
	c.mu.Lock()
	gate, fade, err := c.gate, c.fade, c.err
	c.mu.Unlock()
	if gate != nil {
		unpark := c.park()
		<-gate
		unpark()
	}
	if err != nil {
		return err
	}
	if fade != nil {
		c.send(*fade)
	}
	return nil
}

func (c *fakeConn) Close() error {
	c.once.Do(func() { close(c.states) })
	return nil
}

// rig is the module on a modtest host, with a fake switcher for each
// host, and the states of each open source.
type rig struct {
	t     *testing.T
	h     *modtest.Host
	conns map[string]*fakeConn
	mu    sync.Mutex
	seen  map[string][]state.State
}

func newRig(t *testing.T, switchers ...Switcher) *rig {
	g := &rig{t: t, h: modtest.New(t0), conns: map[string]*fakeConn{}, seen: map[string][]state.State{}}
	for _, s := range switchers {
		g.conns[s.Host] = newConn(s.Host)
		g.conns[s.Host].park = g.h.Park
	}
	g.h.Mount(New(Options{Dial: func(host string, _ func(string)) Conn { return g.conns[host] }}), Config{Switchers: switchers})
	for _, s := range switchers {
		ref := core.SourceRef{Name: Source, Args: []string{s.Name}}
		g.h.OnLoop(func() {
			g.h.Watch(ref, func(st state.State) {
				g.mu.Lock()
				defer g.mu.Unlock()
				g.seen[s.Name] = append(g.seen[s.Name], st)
			})
		})
	}
	t.Cleanup(g.h.Close)
	return g
}

// now gives the last state of a switcher's source.
func (g *rig) now(name string) state.State {
	g.t.Helper()
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.seen[name]
	if len(s) == 0 {
		g.t.Fatalf("no state of %s", name)
	}
	return s[len(s)-1]
}

// emits gives the number of states of a switcher so far.
func (g *rig) emits(name string) int {
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.seen[name])
}

// get gives a field of a state, or "".
func get(s state.State, k string) string {
	v, _ := s.Get(k)
	return v
}

func (g *rig) progress(name string) float64 {
	g.t.Helper()
	p, err := strconv.ParseFloat(get(g.now(name), "progress"), 64)
	if err != nil {
		g.t.Fatalf("progress of %+v: %v", g.now(name), err)
	}
	return p
}

// fade runs the action as work of the host, so that Settle counts it.
// The result comes on the channel.
func (g *rig) fade(name string) <-chan core.Result {
	ch := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: Fade, Args: []string{name}}, func(r core.Result) { ch <- r })
	return ch
}

// toggle waits for the next toggle and gives its host.
func (g *rig) toggle(host string) {
	g.t.Helper()
	select {
	case got := <-g.conns[host].toggled:
		if got != host {
			g.t.Fatalf("toggle of %s", got)
		}
	case <-time.After(10 * time.Second):
		g.t.Fatalf("no toggle of %s", host)
	}
}

func noToggle(t *testing.T, c *fakeConn) {
	t.Helper()
	select {
	case h := <-c.toggled:
		t.Fatalf("a toggle of %s ran", h)
	case <-time.After(20 * time.Millisecond):
	}
}

func result(t *testing.T, ch <-chan core.Result) core.Result {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("the action never ended")
		return core.Result{}
	}
}

var studio = Switcher{Name: "studio", Host: "10.0.0.227"}

// A missing switcher is the state "offline". The driver connects
// again by itself: each status is a state.
func TestOfflineIsAState(t *testing.T) {
	g := newRig(t, studio)
	if s := g.now("studio"); s.Name != "offline" || get(s, "host") != "10.0.0.227" || get(s, "switcher") != "offline" {
		t.Fatalf("start %+v", s)
	}
	c := g.conns["10.0.0.227"]
	for _, st := range []FadeState{Live, Offline, Black, Offline, Live} {
		c.send(Status{State: st})
		if s := g.now("studio"); s.Name != string(st) || get(s, "switcher") != string(st) {
			t.Errorf("after %s: %+v", st, s)
		}
	}
	// A status that does not change the state does not emit.
	n := g.emits("studio")
	c.send(Status{State: Live})
	if g.emits("studio") != n {
		t.Error("the same status emitted")
	}
}

// Offline, the action fails at once: no fade shows, and no toggle runs.
func TestFadeOffline(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	n := g.emits("studio")
	r := result(t, g.fade("studio"))
	if !r.Failed() || r.Stderr != "atem 10.0.0.227 is offline" {
		t.Errorf("result %+v", r)
	}
	if s := g.now("studio"); s.Name != "offline" || g.emits("studio") != n {
		t.Errorf("state %+v, %d emits", s, g.emits("studio")-n)
	}
	noToggle(t, c)
}

// A fade that waits for its device lane does not fail: the time of
// fadeWait starts when the action has the lanes.
func TestFadeWaitsForTheLane(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	c.fade = &Status{State: Transition, Remaining: 25, Rate: 25}
	release, err := g.h.DeviceLane("studio").Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ch := g.fade("studio")
	noToggle(t, c)
	// The action waits for the lane and is not parked: no Settle here.
	g.h.FakeClock().Advance(2 * fadeWait)
	select {
	case r := <-ch:
		t.Fatalf("the fade ended while it waited for the lane: %+v", r)
	case <-time.After(20 * time.Millisecond):
	}
	release()
	g.toggle("10.0.0.227")
	if r := result(t, ch); r.Failed() {
		t.Errorf("result %+v", r)
	}
}

// cancelled is an Exec whose waits fail: the engine stopped.
type cancelled struct{ core.Exec }

func (cancelled) Wait(context.Context, core.SourceRef, func(state.State) bool) (state.State, error) {
	return state.State{}, context.Canceled
}

// When the engine stops while an action waits for its fade, the action
// fails and forgets the outcome of its fade.
func TestFadeForgetsAtTheStop(t *testing.T) {
	h := modtest.New(t0)
	defer h.Close()
	c := newConn("h")
	// mount, unlike Mount, gives no unmount: the close ends the reader.
	defer c.Close()
	var mt *mounted
	h.OnLoop(func() {
		mt = (&mod{o: Options{Dial: func(string, func(string)) Conn { return c }}}).mount(h, Config{Switchers: []Switcher{{Name: "s", Host: "h"}}})
	})
	c.send(Status{State: Live})
	r := fadeAction{mt}.Do(context.Background(), cancelled{}, nil)
	if !r.Failed() {
		t.Errorf("result %+v", r)
	}
	h.Settle()
	var n int
	h.OnLoop(func() { n = len(mt.list[0].taps) })
	if n != 0 {
		t.Errorf("%d outcomes kept", n)
	}
}

// With no driver, each switcher is offline, and the action fails.
func TestNoDriver(t *testing.T) {
	h := modtest.New(t0)
	defer h.Close()
	h.Mount(New(Options{}), Config{Switchers: []Switcher{{Name: "s", Host: "h"}}})
	if r := h.Run(core.ActionRef{Name: Fade}); !r.Failed() || r.Stderr != "atem h is offline" {
		t.Errorf("result %+v", r)
	}
}

// A fade shows at once, follows the frames on each tick, and ends with
// the state of the switcher.
func TestFadeToBlack(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	c.fade = &Status{State: Transition, Remaining: 25, Rate: 25}
	r := result(t, g.fade("studio"))
	if r.Failed() {
		t.Fatalf("result %+v", r)
	}
	if s := g.now("studio"); s.Name != "fading" || get(s, "to") != "black" || get(s, "switcher") != "transition" {
		t.Fatalf("fading %+v", s)
	}
	if p := g.progress("studio"); p != 0 {
		t.Errorf("start %v", p)
	}
	// The frames only change the progress: the tick emits it.
	n := g.emits("studio")
	for r := 24; r >= 5; r-- {
		c.send(Status{State: Transition, Remaining: r, Rate: 25})
	}
	if g.emits("studio") != n {
		t.Error("the frames emitted")
	}
	g.h.Advance(frameEvery)
	if g.emits("studio") != n+1 || g.progress("studio") != 0.8 {
		t.Errorf("tick: %d emits, %+v", g.emits("studio")-n, g.now("studio"))
	}
	c.send(Status{State: Black})
	if s := g.now("studio"); s.Name != "black" || get(s, "progress") != "" {
		t.Errorf("black %+v", s)
	}
	// The ticks stop with the fade.
	n = g.emits("studio")
	g.h.Advance(10 * frameEvery)
	if g.emits("studio") != n {
		t.Error("ticks after the fade")
	}
}

// Before the fade starts, the progress laps from the action. When no
// fade starts within fadeWait, the action fails, and the state is the
// switcher's again.
func TestFadeDoesNotStart(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Black})
	ch := g.fade("studio")
	g.toggle("10.0.0.227")
	g.h.Settle()
	if s := g.now("studio"); s.Name != "fading" || get(s, "to") != "live" || g.progress("studio") != minProgress {
		t.Fatalf("start %+v", s)
	}
	g.h.Advance(960 * time.Millisecond)
	if p := g.progress("studio"); p < 0.959 || p > 0.961 {
		t.Errorf("at 960 ms %v", p)
	}
	g.h.Advance(40 * time.Millisecond)
	r := result(t, ch)
	if !r.Failed() || r.Stderr != "the ATEM 10.0.0.227 did not start a fade" {
		t.Errorf("result %+v", r)
	}
	if s := g.now("studio"); s.Name != "black" {
		t.Errorf("after %+v", s)
	}
	// A late fade still shows, from the switcher.
	c.send(Status{State: Transition, Remaining: 20, Rate: 25})
	if s := g.now("studio"); s.Name != "fading" || get(s, "to") != "live" {
		t.Errorf("late %+v", s)
	}
}

// With no rate, the progress laps from the start of the fade.
func TestFadeLapsWithNoRate(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	c.fade = &Status{State: Transition, Remaining: 10}
	g.h.Advance(80 * time.Millisecond)
	if r := result(t, g.fade("studio")); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	g.h.Advance(960 * time.Millisecond)
	if p := g.progress("studio"); p < 0.959 || p > 0.961 {
		t.Errorf("at 960 ms %v", p)
	}
	g.h.Advance(80 * time.Millisecond)
	if p := g.progress("studio"); p < 0.039 || p > 0.041 {
		t.Errorf("after a lap %v", p)
	}
}

// A fade from the switcher's own button shows with the direction from
// the state before it.
func TestFadeFromTheButton(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	c.send(Status{State: Transition, Remaining: 15, Rate: 25})
	if s := g.now("studio"); s.Name != "fading" || get(s, "to") != "black" || g.progress("studio") != 0.4 {
		t.Errorf("to black %+v", s)
	}
	c.send(Status{State: Black})
	c.send(Status{State: Transition, Remaining: 25, Rate: 25})
	if s := g.now("studio"); s.Name != "fading" || get(s, "to") != "live" {
		t.Errorf("to live %+v", s)
	}
	// No action waits: nothing fails after fadeWait.
	g.h.Advance(2 * time.Second)
	if s := g.now("studio"); s.Name != "fading" {
		t.Errorf("after 2 s %+v", s)
	}
}

// A failed toggle ends the fade at once, and the action fails.
func TestToggleFails(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	c.err = errors.New("atem 10.0.0.227: connection lost")
	r := result(t, g.fade("studio"))
	if !r.Failed() || r.Stderr != "atem 10.0.0.227: connection lost" {
		t.Errorf("result %+v", r)
	}
	if s := g.now("studio"); s.Name != "live" {
		t.Errorf("state %+v", s)
	}
}

// While a fade shows, the action does nothing.
func TestFadeWhileFading(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	c.send(Status{State: Transition, Remaining: 20, Rate: 25})
	if r := result(t, g.fade("studio")); r.Failed() {
		t.Errorf("result %+v", r)
	}
	noToggle(t, c)
}

// The action takes the switcher's device lane: a command of another
// module to the same switcher holds it back. Two switchers do not wait
// for each other.
func TestDeviceLane(t *testing.T) {
	a, b := Switcher{Name: "a", Host: "ha"}, Switcher{Name: "b", Host: "hb"}
	g := newRig(t, a, b)
	for _, h := range []string{"ha", "hb"} {
		g.conns[h].send(Status{State: Live})
		g.conns[h].fade = &Status{State: Transition, Remaining: 25, Rate: 25}
	}
	release, err := g.h.DeviceLane("a").Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ra := g.fade("a")
	noToggle(t, g.conns["ha"])
	// The other switcher goes on.
	if r := result(t, g.fade("b")); r.Failed() {
		t.Errorf("b %+v", r)
	}
	g.toggle("hb")
	release()
	g.toggle("ha")
	if r := result(t, ra); r.Failed() {
		t.Errorf("a %+v", r)
	}
}

// Two fades of one switcher never overlap: the second toggle waits for
// the first one. Here no fade starts, so both fail at fadeWait.
func TestOneToggleAtATime(t *testing.T) {
	g := newRig(t, studio)
	c := g.conns["10.0.0.227"]
	c.send(Status{State: Live})
	gate := make(chan struct{})
	c.gate = gate
	first := g.fade("studio")
	g.toggle("10.0.0.227")
	// The first fade fails at fadeWait, while its toggle still runs.
	g.h.Settle()
	g.h.Advance(fadeWait)
	second := g.fade("studio")
	noToggle(t, c)
	close(gate)
	r1 := result(t, first)
	g.toggle("10.0.0.227")
	// The time of the second fade starts when it has the lanes.
	g.h.Settle()
	g.h.Advance(fadeWait - time.Millisecond)
	if s := g.now("studio"); s.Name != "fading" {
		t.Errorf("the second fade failed early: %+v", s)
	}
	g.h.Advance(time.Millisecond)
	r2 := result(t, second)
	if !r1.Failed() || !r2.Failed() {
		t.Errorf("first %+v, second %+v", r1, r2)
	}
}

// One switcher: the argument can be left out. A bad name fails.
func TestArguments(t *testing.T) {
	g := newRig(t, studio)
	g.conns["10.0.0.227"].send(Status{State: Live})
	g.conns["10.0.0.227"].err = errors.New("offline")
	if r := g.h.Run(core.ActionRef{Name: Fade}); r.Stderr != "offline" {
		t.Errorf("no argument %+v", r)
	}
	if r := g.h.Run(core.ActionRef{Name: Fade, Args: []string{"other"}}); r.Stderr != `no switcher "other" in the "atem" section` {
		t.Errorf("bad name %+v", r)
	}
}
