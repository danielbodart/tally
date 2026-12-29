package camera

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// The state of the camera, from the power, the switcher and the use.
func TestStates(t *testing.T) {
	for _, c := range []struct {
		power, atem string
		use         bool
		want        string
		busy, quick bool
	}{
		{powerOff, "offline", false, "off", false, true},
		{powerOff, "live", true, "off", false, true},
		{powerUnknown, "offline", false, "unknown", false, true},
		{powerOn, "offline", false, "starting", true, false},
		{powerOn, "live", false, "ready", false, false},
		{powerOn, "live", true, "live", false, false},
		{powerOn, "black", true, "ftb", false, false},
		{powerUnknown, "live", false, "ready", false, false},
	} {
		cm := &cam{power: c.power, atem: state.New(c.atem, "switcher", c.atem), use: Use{On: c.use}}
		s := cm.state()
		if s.Name != c.want || s.Busy != c.busy || s.Quick != c.quick {
			t.Errorf("%s %s %v: %+v", c.power, c.atem, c.use, s)
		}
	}
	// While the switcher fades, the state is "fading", with the state
	// at the end of the fade.
	for _, c := range []struct {
		to   string
		use  bool
		want string
	}{{"black", true, "ftb"}, {"live", false, "ready"}, {"live", true, "live"}} {
		cm := &cam{power: powerOn, use: Use{On: c.use},
			atem: state.New("fading", "switcher", "transition", "to", c.to, "progress", "0.5")}
		s := cm.state()
		if target, _ := s.Get("target"); s.Name != "fading" || target != c.want || s.Values["progress"] != "0.5" {
			t.Errorf("to %s: %+v", c.to, s)
		}
	}
}

// fakeAtem is the source "atem" and the action "atem.fade" of the ATEM
// module: the test moves the state and gives the result of the fade.
type fakeAtem struct {
	mu    sync.Mutex
	emit  func(state.State)
	args  []string
	fades [][]string
	fail  string
	// during are the states that the fade action emits before its
	// result, as the atem module does.
	during []string
}

func (a *fakeAtem) Open(env core.Env, emit func(state.State)) core.Handle {
	a.mu.Lock()
	a.emit, a.args = emit, env.Args
	a.mu.Unlock()
	emit(state.New("offline", "host", "10.0.0.227", "switcher", "offline"))
	return fakeHandle{}
}

func (a *fakeAtem) set(name string) {
	a.mu.Lock()
	emit := a.emit
	a.mu.Unlock()
	emit(state.New(name, "host", "10.0.0.227", "switcher", name))
}

func (a *fakeAtem) Do(_ context.Context, _ core.Exec, args []string) core.Result {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fades = append(a.fades, args)
	for _, name := range a.during {
		a.emit(state.New(name, "host", "10.0.0.227", "switcher", name))
	}
	if a.fail != "" {
		return core.Result{Code: 1, Stderr: a.fail}
	}
	return core.Result{}
}

type fakeHandle struct{}

func (fakeHandle) Refresh(done func()) {
	if done != nil {
		done()
	}
}
func (fakeHandle) Close() {}

// runner is the command runner: it keeps each command, and the power
// status says what power holds.
type runner struct {
	mu    sync.Mutex
	power string
	ran   []string
}

func (r *runner) run(argv []string) command.Output {
	r.mu.Lock()
	defer r.mu.Unlock()
	cmd := strings.Join(argv, " ")
	r.ran = append(r.ran, cmd)
	switch cmd {
	case "studio status":
		if r.power == "" {
			return command.Output{Code: 1, Stderr: "no answer"}
		}
		return command.Output{Stdout: r.power + "\n"}
	case "studio on":
		r.power = "on"
	case "studio off":
		r.power = "off"
	}
	return command.Output{}
}

// took gives the commands so far and forgets them.
func (r *runner) took() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.ran
	r.ran = nil
	return out
}

type rig struct {
	t    *testing.T
	h    *modtest.Host
	r    *runner
	atem *fakeAtem
	ref  core.SourceRef
	mu   sync.Mutex
	now  state.State
	seen []string
}

var entry = Entry{Slot: "cam", Atem: "studio", On: []string{"studio", "on"}, Off: []string{"studio", "off"},
	Status: []string{"studio", "status"}, Every: defaultEvery}

func newRig(t *testing.T, power string) *rig {
	g := &rig{t: t, h: modtest.New(t0), r: &runner{power: power}, atem: &fakeAtem{},
		ref: core.SourceRef{Name: Source, Args: []string{"cam"}}}
	t.Cleanup(g.h.Close)
	g.h.Mount(command.New(command.Options{Run: g.r.run}), nil)
	g.h.OnLoop(func() {
		g.h.Source(atemSource, g.atem)
		g.h.Action(atemFade, g.atem)
	})
	g.h.Mount(New(Options{}), Config{Entries: []Entry{entry}})
	g.h.OnLoop(func() {
		g.h.Watch(g.ref, func(s state.State) {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.now = s
			g.seen = append(g.seen, seen(s))
		})
	})
	return g
}

// seen is a state in short: its name, and "!" when it shows a failure.
func seen(s state.State) string {
	if s.Bool("failed") {
		return s.Name + "!"
	}
	return s.Name
}

// draws gives the states since the last call.
func (g *rig) draws() []string {
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.seen
	g.seen = nil
	return d
}

func (g *rig) state() state.State {
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.now
}

// set moves the switcher, and settles.
func (g *rig) set(name string) {
	g.atem.set(name)
	g.h.Settle()
}

func (g *rig) toggle() core.Result {
	return g.h.Run(core.ActionRef{Name: Toggle, Args: []string{"cam"}})
}

// The power status runs at the open of the source, and every Every.
func TestPowerStatus(t *testing.T) {
	g := newRig(t, "off")
	if s := g.state(); s.Name != "off" {
		t.Errorf("start %+v", s)
	}
	if got := g.r.took(); !slices.Equal(got, []string{"studio status"}) {
		t.Errorf("open ran %q", got)
	}
	g.h.Advance(defaultEvery)
	if got := g.r.took(); !slices.Equal(got, []string{"studio status"}) {
		t.Errorf("30 s ran %q", got)
	}
	// A refresh runs nothing: the status keeps its own time.
	g.h.OnLoop(func() { g.h.RefreshSource(g.ref, nil) })
	if got := g.r.took(); len(got) != 0 {
		t.Errorf("refresh ran %q", got)
	}
}

// With the power off, a tap turns it on: the key shows STARTING at once,
// and the status runs again soon after.
func TestTapPowersOn(t *testing.T) {
	g := newRig(t, "off")
	g.r.took()
	if r := g.toggle(); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	if s := g.state(); s.Name != "starting" || !s.Busy {
		t.Errorf("after the tap %+v", s)
	}
	if l := g.h.Logs(); !slices.Equal(l, []string{"cam: camera power on: studio on"}) {
		t.Errorf("logs %q", l)
	}
	if got := g.r.took(); !slices.Equal(got, []string{"studio on", "studio status"}) {
		t.Errorf("ran %q", got)
	}
	g.h.Advance(3 * time.Second)
	g.h.Advance(7 * time.Second)
	if got := g.r.took(); !slices.Equal(got, []string{"studio status", "studio status"}) {
		t.Errorf("polls ran %q", got)
	}
	// A connect of the switcher: READY.
	g.set("live")
	if s := g.state(); s.Name != "ready" || s.Busy {
		t.Errorf("ready %+v", s)
	}
}

// While the switcher starts, a tap does nothing.
func TestTapWhileStarting(t *testing.T) {
	g := newRig(t, "on")
	if r := g.toggle(); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	if l := g.h.Logs(); !slices.Equal(l, []string{"cam: the ATEM 10.0.0.227 starts; the tap does nothing"}) {
		t.Errorf("logs %q", l)
	}
	if len(g.atem.fades) != 0 {
		t.Errorf("fades %q", g.atem.fades)
	}
}

// With the switcher on air, a tap fades with "atem.fade" of the
// switcher. A failed fade logs, and shows "failed" for module.FailFor.
func TestTapFades(t *testing.T) {
	g := newRig(t, "on")
	g.set("live")
	if r := g.toggle(); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	g.h.Settle()
	if !slices.EqualFunc(g.atem.fades, [][]string{{"studio"}}, slices.Equal) {
		t.Errorf("fades %q", g.atem.fades)
	}
	g.atem.fail = "the ATEM 10.0.0.227 did not start a fade"
	g.toggle()
	if s := g.state(); !s.Bool("failed") || s.Name != "ready" {
		t.Errorf("failed %+v", s)
	}
	if l := g.h.Logs(); !slices.Equal(l, []string{"cam: the ATEM 10.0.0.227 did not start a fade"}) {
		t.Errorf("logs %q", l)
	}
	g.h.Advance(module.FailFor - time.Millisecond)
	if !g.state().Bool("failed") {
		t.Error("the failure went early")
	}
	g.h.Advance(time.Millisecond)
	if s := g.state(); s.Bool("failed") {
		t.Errorf("after %+v", s)
	}
}

// A disconnect of the switcher runs the power status: the power may be
// off. The power status wins over the switcher.
func TestDisconnectRunsTheStatus(t *testing.T) {
	g := newRig(t, "on")
	g.set("live")
	g.r.took()
	g.r.mu.Lock()
	g.r.power = "off"
	g.r.mu.Unlock()
	g.set("offline")
	if got := g.r.took(); !slices.Equal(got, []string{"studio status"}) {
		t.Errorf("ran %q", got)
	}
	if s := g.state(); s.Name != "off" || !s.Quick {
		t.Errorf("off %+v", s)
	}
}

// "camera.power" turns the power off, and needs "on" or "off".
func TestPowerAction(t *testing.T) {
	g := newRig(t, "on")
	g.set("live")
	if r := g.h.Run(core.ActionRef{Name: Power, Args: []string{"cam", "off"}}); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	if s := g.state(); s.Name != "off" {
		t.Errorf("off %+v", s)
	}
	if r := g.h.Run(core.ActionRef{Name: Power, Args: []string{"cam"}}); r.Stderr != `needs "on" or "off" after the id` {
		t.Errorf("no word %+v", r)
	}
	if r := g.h.Run(core.ActionRef{Name: Power, Args: []string{"other", "on"}}); r.Stderr != `no camera "other" in the "camera" section` {
		t.Errorf("bad id %+v", r)
	}
}

func icon(n string) *theme.Icon {
	i, _ := theme.IconOf(n)
	return &i
}

// The icons of the faces: one pointer for each, as the config has them.
var camIcon, ftbIcon = icon("camera"), icon("camera-off")

// face gives the faces of the camera states, as Dan's desk has them.
func face(s state.State) view.Face {
	f := view.Face{Icon: camIcon, Label: "Camera"}
	switch s.Name {
	case "ready":
		f.Sub, f.Tone = "Ready", "on"
	case "live":
		f.Sub, f.Tone = "Live", "active"
	case "ftb":
		f.Sub, f.Tone, f.Icon = "FTB", "alert", ftbIcon
	case "fading":
		f.Sub, f.Tone = "Fading", "idle"
	}
	return f
}

// The overlay: the words of a hold, the ring of a fade, the name of the
// program, and the failure face.
func TestOverlay(t *testing.T) {
	x := func(s state.State, hold float64) module.Ctx {
		return module.Ctx{Slot: "cam", State: s, Hold: hold, Face: face}
	}
	ready := state.New("ready", "base", "ready")
	for _, c := range []struct {
		hold float64
		word string
	}{{0.3, "Hold"}, {0.7, "Off?"}, {1, "Off"}} {
		f := overlay(face(ready), x(ready, c.hold))
		if f.Sub != c.word || f.Badge != view.BadgePower || f.Hold != c.hold || f.Tone != "on" {
			t.Errorf("hold %v: %+v", c.hold, f)
		}
	}
	if f := overlay(face(ready), x(ready, 1)); *f.Icon != *offIcon {
		t.Errorf("hold done: icon %v", f.Icon)
	}
	fading := state.New("fading", "base", "ready", "target", "ftb", "progress", "0")
	f := overlay(face(fading), x(fading, 0))
	if f.Hold != minRing || f.RingTone != "alert" || f.Icon != ftbIcon || f.Sub != "Fading" {
		t.Errorf("fading %+v", f)
	}
	live := state.New("live", "base", "live", "app", "zoom")
	if f := overlay(face(live), x(live, 0)); f.Sub != "zoom" || f.SubFallback != "Live" {
		t.Errorf("live %+v", f)
	}
	starting := state.New("starting", "base", "starting")
	if f := overlay(face(starting), x(starting, 0)); f.RingTone != "on" {
		t.Errorf("starting %+v", f)
	}
	failed := state.New("ready", "base", "ready", "failed", "true")
	if f := overlay(face(failed), x(failed, 0)); !f.Warn {
		t.Errorf("failed %+v", f)
	}
}

// The source tells its state at once at the open, before any input. A
// power status that fails and a switcher that is offline leave it
// "unknown": Quick, so a tap turns the power on and a hold does nothing.
func TestUnknownAtTheStart(t *testing.T) {
	g := newRig(t, "")
	if s := g.state(); s.Name != "unknown" || !s.Quick || s.Busy {
		t.Errorf("start %+v", s)
	}
	if got := g.r.took(); !slices.Equal(got, []string{"studio status"}) {
		t.Errorf("ran %q", got)
	}
}

// While the fade of a tap runs, a change away from "fading" waits for
// the result of the action: the key draws once, the end state or the
// failure, not the end state and then the failure.
func TestTapDrawsOnceAtTheResult(t *testing.T) {
	g := newRig(t, "on")
	g.set("live")
	g.draws()
	g.atem.during = []string{"fading", "black"}
	if r := g.toggle(); r.Failed() {
		t.Fatalf("result %+v", r)
	}
	if d := g.draws(); !slices.Equal(d, []string{"fading", "ftb"}) {
		t.Errorf("to black: draws %q", d)
	}
	g.atem.during = []string{"fading", "live"}
	g.atem.fail = "the fade stopped"
	g.toggle()
	if d := g.draws(); !slices.Equal(d, []string{"fading", "ready!"}) {
		t.Errorf("failed: draws %q", d)
	}
}
