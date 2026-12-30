package denon

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// fakeConn is a receiver that the test moves.
type fakeConn struct {
	host   string
	states chan Status
	// sent gets each command.
	sent chan string
	mu   sync.Mutex
	// gate, when set, holds each send until it closes. The held send is
	// parked, so that Settle does not wait for it.
	gate chan struct{}
	park func() (unpark func())
	err  error
	// onSend, when set, runs after each send, in the goroutine of the
	// action.
	onSend func(cmd string)
	once   sync.Once
	// echo, when set, is the receiver's status: the fake takes PWON,
	// PWSTANDBY and SI<code>, and sends the new status, as a receiver
	// does. ignore is a prefix of the commands that it ignores.
	echo   *Status
	ignore string
}

// answer makes the fake take the power and the input commands, from st.
func (c *fakeConn) answer(st Status) {
	c.mu.Lock()
	c.echo = &st
	c.mu.Unlock()
	c.send(st)
}

// take changes the echo status for a command, and gives it.
func (c *fakeConn) take(cmd string) (Status, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.echo == nil || c.ignore != "" && strings.HasPrefix(cmd, c.ignore) {
		return Status{}, false
	}
	st := c.echo.clone()
	switch {
	case cmd == "PWON":
		st.Power = On
	case cmd == "PWSTANDBY":
		st.Power = Standby
	case strings.HasPrefix(cmd, "SI") && !strings.HasSuffix(cmd, "?"):
		st.Input = cmd[2:]
	default:
		return Status{}, false
	}
	c.echo = &st
	return st, true
}

func newConn(host string) *fakeConn {
	return &fakeConn{host: host, states: make(chan Status), sent: make(chan string, 64)}
}

// send sends a status, and waits until the module took it: the channel
// has no buffer, and the second send waits until the reader posted the
// first.
func (c *fakeConn) send(s Status) {
	c.states <- s
	c.states <- s
}

func (c *fakeConn) States() <-chan Status { return c.states }

func (c *fakeConn) Send(_ context.Context, cmd string) error {
	c.mu.Lock()
	gate, err := c.gate, c.err
	c.mu.Unlock()
	if gate != nil {
		unpark := c.park()
		<-gate
		unpark()
	}
	c.sent <- c.host + " " + cmd
	c.mu.Lock()
	onSend := c.onSend
	c.mu.Unlock()
	if onSend != nil {
		onSend(cmd)
	}
	if st, ok := c.take(cmd); ok && err == nil {
		c.send(st)
	}
	return err
}

func (c *fakeConn) Close() error {
	c.once.Do(func() { close(c.states) })
	return nil
}

type rig struct {
	t     *testing.T
	h     *modtest.Host
	conns map[string]*fakeConn
	mu    sync.Mutex
	seen  map[string][]state.State
}

func newRig(t *testing.T, rs ...Receiver) *rig {
	g := &rig{t: t, h: modtest.New(t0), conns: map[string]*fakeConn{}, seen: map[string][]state.State{}}
	for _, r := range rs {
		g.conns[r.Host] = newConn(r.Host)
		g.conns[r.Host].park = g.h.Park
	}
	g.h.Mount(New(Options{Dial: func(host string, _ int, _ func(string)) Conn { return g.conns[host] }}), Config{Receivers: rs})
	t.Cleanup(g.h.Close)
	return g
}

// watch opens a source and records its states.
func (g *rig) watch(name string, args ...string) string {
	ref := core.SourceRef{Name: name, Args: args}
	key := ref.String()
	g.h.OnLoop(func() {
		g.h.Watch(ref, func(st state.State) {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.seen[key] = append(g.seen[key], st)
		})
	})
	return key
}

func (g *rig) now(key string) state.State {
	g.t.Helper()
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.seen[key]
	if len(s) == 0 {
		g.t.Fatalf("no state of %s", key)
	}
	return s[len(s)-1]
}

func (g *rig) emits(key string) int {
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.seen[key])
}

func (g *rig) do(name string, args ...string) <-chan core.Result {
	ch := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: name, Args: args}, func(r core.Result) { ch <- r })
	return ch
}

func (g *rig) run(name string, args ...string) core.Result {
	g.t.Helper()
	return result(g.t, g.do(name, args...))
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

func (g *rig) sent(host string) string {
	g.t.Helper()
	select {
	case s := <-g.conns[host].sent:
		return s
	case <-time.After(10 * time.Second):
		g.t.Fatalf("nothing sent to %s", host)
		return ""
	}
}

func get(s state.State, k string) string {
	v, _ := s.Get(k)
	return v
}

var playroom = Receiver{ID: "playroom", Host: "playroom-avr.lan", Port: 23}

// room is the status of the play room's receiver, from the smoke test.
func room() Status {
	return Status{Online: true, Power: On, Input: "SAT/CBL", HasVolume: true, Volume: 25.5, HasMax: true, Max: 71,
		HasMute: true, SoundMode: "DOLBY SURROUND",
		Names:  map[string]string{"SAT/CBL": "Sky", "GAME": "Switch", "AUX2": "PC", "CD": "CD"},
		Inputs: []Input{{"IRADIO", "IRADIO"}, {"SAT/CBL", "Sky"}, {"GAME", "Switch"}, {"AUX2", "PC"}}}
}

// A receiver with no connection is the state "offline", for every
// source. Each status is a state.
func TestOfflineIsAState(t *testing.T) {
	g := newRig(t, playroom)
	keys := []string{g.watch(PowerSource), g.watch(InputSource), g.watch(LiveSource, "SAT/CBL"), g.watch(VolumeSource),
		g.watch(InputsSource), g.watch(SoundModeSource)}
	for _, k := range keys {
		if s := g.now(k); s.Name != "offline" {
			t.Errorf("%s: %+v", k, s)
		}
	}
	c := g.conns[playroom.Host]
	c.send(room())
	c.send(Status{})
	for _, k := range keys {
		if s := g.now(k); s.Name != "offline" {
			t.Errorf("%s after a drop: %+v", k, s)
		}
	}
}

func TestStates(t *testing.T) {
	g := newRig(t, playroom)
	power, input, live, other := g.watch(PowerSource), g.watch(InputSource), g.watch(LiveSource, "SAT/CBL"), g.watch(LiveSource, "GAME")
	volume, inputs, mode := g.watch(VolumeSource), g.watch(InputsSource), g.watch(SoundModeSource)
	g.conns[playroom.Host].send(room())
	for _, c := range []struct {
		key  string
		want state.State
	}{
		{power, state.New("on")},
		{input, state.New("SAT/CBL", "code", "SAT/CBL", "label", "Sky", "power", "on", "index", "1")},
		{live, state.New("live", "code", "SAT/CBL", "label", "Sky", "input", "SAT/CBL")},
		{other, state.New("idle", "code", "GAME", "label", "Switch", "input", "SAT/CBL")},
		{volume, state.New("on", "muted", "false", "level", "35.9", "volume", "25.5", "db", "-54.5", "max", "71")},
		{inputs, state.New("ready", "count", "4", "input", "SAT/CBL", "index", "1",
			"code.0", "IRADIO", "label.0", "IRADIO", "code.1", "SAT/CBL", "label.1", "Sky",
			"code.2", "GAME", "label.2", "Switch", "code.3", "AUX2", "label.3", "PC")},
		{mode, state.New("DOLBY SURROUND", "mode", "DOLBY SURROUND")},
	} {
		if s := g.now(c.key); !s.Equal(c.want) {
			t.Errorf("%s: %+v, want %+v", c.key, s, c.want)
		}
	}
	// In standby the receiver keeps its input: the input key is not live.
	st := room()
	st.Power, st.Muted = Standby, true
	n := g.emits(inputs)
	g.conns[playroom.Host].send(st)
	if s := g.now(live); s.Name != "standby" {
		t.Errorf("live in standby: %+v", s)
	}
	if s := g.now(volume); s.Name != "standby" || get(s, "muted") != "true" {
		t.Errorf("volume in standby: %+v", s)
	}
	// A source whose state did not change does not emit.
	if g.emits(inputs) != n {
		t.Error("the input list emitted with no change")
	}
	st.Power = On
	g.conns[playroom.Host].send(st)
	if s := g.now(volume); s.Name != "muted" {
		t.Errorf("muted: %+v", s)
	}
	// Before the reply to SSSOD, the list has no items.
	st.Inputs = nil
	g.conns[playroom.Host].send(st)
	if s := g.now(inputs); !s.Equal(state.New("loading", "count", "0", "input", "SAT/CBL")) {
		t.Errorf("inputs before SSSOD: %+v", s)
	}
}

func TestActions(t *testing.T) {
	g := newRig(t, playroom)
	g.conns[playroom.Host].answer(room())
	live, volume := g.watch(LiveSource, "GAME"), g.watch(VolumeSource)
	h := playroom.Host
	for _, c := range []struct {
		name, arg, want string
	}{
		{InputAction, "GAME", "SIGAME|SI?"},
		{PowerAction, "toggle", "PWSTANDBY|PW?"},
		{PowerAction, "toggle", "PWON|PW?"},
		{PowerAction, "standby", "PWSTANDBY|PW?"},
		{PowerAction, "on", "PWON|PW?"},
		{MuteAction, "toggle", "MUON|MU?"},
		{MuteAction, "toggle", "MUOFF|MU?"},
		{MuteAction, "on", "MUON|MU?"},
		{MuteAction, "off", "MUOFF|MU?"},
		{VolumeAction, "+2", "MV275|MV?"},
		{VolumeAction, "+2", "MV295|MV?"},
		{VolumeAction, "-0.5", "MV29|MV?"},
		{VolumeAction, "45.3", "MV455|MV?"},
		{VolumeAction, "5", "MV05|MV?"},
		{VolumeAction, "+100", "MV71|MV?"},
		{VolumeAction, "-100", "MV00|MV?"},
		{RawAction, "MSSTEREO", "MSSTEREO|MS?"},
		{RawAction, "SSFUN ?", "SSFUN ?"},
		{RawAction, "PSDYNVOL MED", "PSDYNVOL MED"},
	} {
		if r := g.run(c.name, c.arg); r.Failed() {
			t.Errorf("%s %s: %+v", c.name, c.arg, r)
			continue
		}
		// Each command is followed by the query of what it changed.
		for _, want := range strings.Split(c.want, "|") {
			if got := g.sent(h); got != h+" "+want {
				t.Errorf("%s %s: sent %q, want %q", c.name, c.arg, got, want)
			}
		}
	}
	select {
	case s := <-g.conns[h].sent:
		t.Errorf("more sent: %q", s)
	default:
	}
	// The changes show.
	if s := g.now(live); s.Name != "live" {
		t.Errorf("live %+v", s)
	}
	if s := g.now(volume); s.Name != "on" || get(s, "volume") != "0" {
		t.Errorf("volume %+v", s)
	}
	// The volume action gives the new state of the volume to its dial.
	r := g.run(VolumeAction, "+1")
	if r.State == nil || r.State.Name != "on" || get(*r.State, "volume") != "1" || get(*r.State, "level") != "1.4" {
		t.Errorf("result %+v", r)
	}
	g.sent(h)
	g.sent(h)
}

// The connection drops after the command went out and before the
// action shows its change: the receiver stays offline. The change does
// not write an old "on" over it.
func TestActionAfterADrop(t *testing.T) {
	g := newRig(t, playroom)
	c := g.conns[playroom.Host]
	c.send(room())
	power, volume := g.watch(PowerSource), g.watch(VolumeSource)
	c.mu.Lock()
	c.onSend = func(cmd string) {
		if cmd == "MV275" {
			// The reader posts the offline status before the action
			// posts its change.
			c.send(Status{})
		}
	}
	c.mu.Unlock()
	if r := g.run(VolumeAction, "+2"); r.Failed() || r.State == nil || r.State.Name != "offline" {
		t.Errorf("result %+v", r)
	}
	if s := g.now(power); s.Name != "offline" {
		t.Errorf("power %+v", s)
	}
	if s := g.now(volume); s.Name != "offline" {
		t.Errorf("volume %+v", s)
	}
}

func TestActionsFail(t *testing.T) {
	g := newRig(t, playroom)
	h := playroom.Host
	// Offline, an action fails at once.
	if r := g.run(PowerAction, "on"); !r.Failed() || r.Stderr != "denon playroom-avr.lan is offline" {
		t.Errorf("offline %+v", r)
	}
	st := room()
	st.HasVolume = false
	g.conns[h].send(st)
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{PowerAction, []string{"up"}, `takes "on", "standby" or "toggle", not "up"`},
		{MuteAction, []string{"yes"}, `takes "on", "off" or "toggle"`},
		{VolumeAction, []string{"loud"}, `takes +N, -N or a level`},
		{VolumeAction, []string{"+1"}, `the volume is not known yet`},
		{InputAction, []string{"SAT CBL"}, `takes the code of an input`},
		{RawAction, []string{"PWON\rPWSTANDBY"}, `takes one command`},
		{RawAction, []string{""}, `takes one command`},
		{PowerAction, nil, `takes the id of a receiver`},
		{PowerAction, []string{"lounge", "on"}, `no receiver "lounge"`},
	} {
		if r := g.run(c.name, c.args...); !r.Failed() || !strings.Contains(r.Stderr, c.want) {
			t.Errorf("%s %q: %+v, want %q", c.name, c.args, r, c.want)
		}
	}
	g.conns[h].mu.Lock()
	g.conns[h].err = errors.New("denon playroom-avr.lan is offline")
	g.conns[h].mu.Unlock()
	if r := g.run(PowerAction, "playroom", "on"); !r.Failed() || r.Stderr != "denon playroom-avr.lan is offline" {
		t.Errorf("send failed %+v", r)
	}
	select {
	case s := <-g.conns[h].sent:
		if s != h+" PWON" {
			t.Errorf("sent %q", s)
		}
	default:
		t.Error("no send")
	}
	select {
	case s := <-g.conns[h].sent:
		t.Errorf("a bad action sent %q", s)
	default:
	}
}

// Two commands to one receiver are in order; commands to two receivers
// overlap.
func TestLanes(t *testing.T) {
	a := Receiver{ID: "a", Host: "a.lan", Port: 23}
	b := Receiver{ID: "b", Host: "b.lan", Port: 23}
	g := newRig(t, a, b)
	g.conns[a.Host].answer(room())
	g.conns[b.Host].answer(room())
	gate := make(chan struct{})
	g.conns[a.Host].mu.Lock()
	g.conns[a.Host].gate = gate
	g.conns[a.Host].mu.Unlock()
	first := g.do(InputAction, "a", "GAME")
	g.h.Settle()
	// The second waits for the device lane: it is not parked, so the
	// test does not Settle until the gate opens.
	second := g.do(InputAction, "a", "BD")
	// b does not wait for a.
	if r := g.run(PowerAction, "b", "standby"); r.Failed() {
		t.Fatalf("b %+v", r)
	}
	if x, y := g.sent(b.Host), g.sent(b.Host); x != "b.lan PWSTANDBY" || y != "b.lan PW?" {
		t.Errorf("b sent %q then %q", x, y)
	}
	select {
	case s := <-g.conns[a.Host].sent:
		t.Fatalf("a sent %q before the gate opened", s)
	default:
	}
	close(gate)
	result(t, first)
	result(t, second)
	var got []string
	for range 4 {
		got = append(got, g.sent(a.Host))
	}
	if strings.Join(got, ",") != "a.lan SIGAME,a.lan SI?,a.lan SIBD,a.lan SI?" {
		t.Errorf("a sent %q", got)
	}
	// With two receivers, a source needs the id.
	k := g.watch(PowerSource)
	if s := g.now(k); s.Name != "offline" {
		t.Errorf("no id: %+v", s)
	}
	if !strings.Contains(strings.Join(g.h.Logs(), "\n"), "more than one receiver") {
		t.Errorf("logs %q", g.h.Logs())
	}
}

// The power and the input show no change of their own: the state
// comes from the receiver. A receiver that turns on from standby
// ignores the commands for a time: the action sends the command again
// until the receiver tells the new state.
func TestTheInputWaitsForTheReceiver(t *testing.T) {
	g := newRig(t, playroom)
	c := g.conns[playroom.Host]
	st := room()
	st.Power = Standby
	c.answer(st)
	live := g.watch(LiveSource, "BD")
	c.mu.Lock()
	c.ignore = "SI"
	c.mu.Unlock()
	if r := g.run(PowerAction, "on"); r.Failed() {
		t.Fatalf("power %+v", r)
	}
	ch := g.do(InputAction, "BD")
	g.h.Settle()
	if s := g.now(live); s.Name != "idle" {
		t.Errorf("before the receiver took it: %+v", s)
	}
	g.h.Advance(ConfirmEvery)
	g.h.Advance(ConfirmEvery)
	c.mu.Lock()
	c.ignore = ""
	c.mu.Unlock()
	g.h.Advance(ConfirmEvery)
	if r := result(t, ch); r.Failed() {
		t.Fatalf("input %+v", r)
	}
	if s := g.now(live); s.Name != "live" {
		t.Errorf("live %+v", s)
	}
	var got []string
	for len(c.sent) > 0 {
		got = append(got, strings.TrimPrefix(<-c.sent, playroom.Host+" "))
	}
	if want := "PWON,PW?,SIBD,SI?,SIBD,SI?,SIBD,SI?,SIBD,SI?"; strings.Join(got, ",") != want {
		t.Errorf("sent %q, want %s", got, want)
	}
	// A receiver that never takes it fails the action, and the state
	// stays the receiver's.
	c.mu.Lock()
	c.ignore = "SI"
	c.mu.Unlock()
	ch = g.do(InputAction, "GAME")
	g.h.Settle()
	for range ConfirmFor / ConfirmEvery {
		g.h.Advance(ConfirmEvery)
	}
	if r := result(t, ch); !r.Failed() || r.Stderr != "the receiver did not take SIGAME in 10s" {
		t.Errorf("never: %+v", r)
	}
	if s := g.now(live); s.Name != "live" {
		t.Errorf("after the failure: %+v", s)
	}
}

func TestCheck(t *testing.T) {
	parse := func(text string) (any, error) {
		v, err := jsonx.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		o, _ := v.(*jsonx.Object)
		return check(o, module.CheckEnv{})
	}
	got, err := parse(`{"receivers": {"playroom": {"host": "playroom-avr.lan"}, "b": {"host": "10.0.0.2", "port": 2323}}}`)
	if err != nil {
		t.Fatal(err)
	}
	c := got.(Config)
	if len(c.Receivers) != 2 || c.Receivers[0] != playroom || c.Receivers[1] != (Receiver{ID: "b", Host: "10.0.0.2", Port: 2323}) {
		t.Errorf("config %+v", c)
	}
	for text, want := range map[string]string{
		`{}`:                                               "config.denon.receivers: must be an object",
		`{"receivers": {}}`:                                "config.denon.receivers: must be an object",
		`{"receivers": {"a b": {"host": "x"}}}`:            `config.denon.receivers.a b: must be letters`,
		`{"receivers": {"a": {"host": ""}}}`:               "config.denon.receivers.a.host: must be the address",
		`{"receivers": {"a": {}}}`:                         "config.denon.receivers.a.host",
		`{"receivers": {"a": {"host": "x", "port": 0}}}`:   "config.denon.receivers.a.port: must be from 1 to 65535",
		`{"receivers": {"a": {"host": "x", "port": 2.5}}}`: "config.denon.receivers.a.port: must be a whole number",
		`{"receivers": {"a": {"host": "x", "ip": "y"}}}`:   "config.denon.receivers.a",
		`{"receiver": {}}`:                                 "config.denon",
	} {
		if _, err := parse(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
}

// Each source has samples for `tally render`, and the last is offline.
func TestSamples(t *testing.T) {
	m := New(Options{}).(module.Sampler)
	for _, src := range sources() {
		s := m.Samples(src)
		if len(s) < 2 || s[len(s)-1].State.Name != "offline" {
			t.Errorf("%s: %+v", src, s)
		}
	}
	if m.Samples("atem") != nil {
		t.Error("samples of another source")
	}
}
