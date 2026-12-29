package headset

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// desk are Dan's keys and dials that the section names: the mic key and
// dial, the output key, and the Mix dial.
const desk = `"keys": [
	{"id": "mic", "icon": "mic", "label": "Mic", "status": ["mic"]},
	{"id": "headset", "icon": "headset", "label": "Headset", "status": ["setup"], "press": ["switch"]},
	{"id": "plain", "label": "Plain"}],
	"dials": [{"id": "mic-level", "press": ["mic", "toggle"], "panel": {"kind": "level", "label": "Mic"}},
	          {"id": "mix", "turn": ["mix", "{direction}"], "panel": {"kind": "balance", "left": "Voices", "right": "Music"}},
	          {"id": "level", "turn": ["v", "{direction}"], "panel": {"kind": "level", "label": "Volume"}}]`

func parse(section string, withMedia bool) (*config.Config, error) {
	mods := []module.Module{command.New(command.Options{}), audio.New(audio.Options{}), New(Options{})}
	if withMedia {
		mods = append(mods, media.New(media.Options{}))
	}
	reg, err := module.NewRegistry(mods...)
	if err != nil {
		return nil, err
	}
	return config.Parse([]byte(`{"version": 2, `+desk+`, "headset": `+section+`}`), reg)
}

func TestTheSection(t *testing.T) {
	cfg, err := parse(`{"output": "headset", "mic": ["mic", "mic-level"], "mix": "mix", "chat": "right",
		"batteryLow": 30, "batteryCritical": 10, "pauseMedia": true,
		"autoSwitch": {"on": ["switch", "Arctis"], "off": {"action": "media.resume"}}}`, true)
	if err != nil {
		t.Fatal(err)
	}
	sec := cfg.Sections[Name].(Section)
	if sec.Output != "headset" || !slices.Equal(sec.Mic, []string{"mic", "mic-level"}) || sec.MicKey != "mic" ||
		sec.Mix != "mix" || !sec.ChatRight || sec.BatteryLow != 30 || sec.BatteryCritical != 10 || !sec.PauseMedia {
		t.Errorf("the section: %+v", sec)
	}
	if sec.On == nil || sec.On.Name != core.ExecAction || !slices.Equal(sec.On.Args, []string{"switch", "Arctis"}) ||
		sec.Off == nil || sec.Off.Name != "media.resume" {
		t.Errorf("the auto switch: %+v %+v", sec.On, sec.Off)
	}
	want := []string{core.ExecAction, "media.resume", "audio.mute-input", "audio.unmute-input",
		"media.pause-playing", "media.resume", "media.forget-pause"}
	if u := sec.Uses(); !slices.Equal(u, want) {
		t.Errorf("uses %q, want %q", u, want)
	}
	cfg, err = parse(`{"mix": "mix"}`, false)
	if err != nil {
		t.Fatal(err)
	}
	if sec := cfg.Sections[Name].(Section); sec.BatteryLow != DefaultBatteryLow || sec.BatteryCritical != DefaultBatteryCritical || sec.ChatRight {
		t.Errorf("the defaults: %+v", sec)
	}
}

func TestTheErrorsOfTheSection(t *testing.T) {
	for _, c := range []struct {
		section, want string
		media         bool
	}{
		{`{"outptu": "headset"}`, `config.headset.outptu: unknown field`, false},
		{`{"output": ""}`, `config.headset.output: must be the id of a key or a dial, such as "mic"; "" is no id`, false},
		{`{"mix": ""}`, `config.headset.mix: must be the id of a key or a dial`, false},
		{`{"output": "headset", "mic": [""]}`, `config.headset.mic[0]: must be the id of a key or a dial`, false},
		{`{"output": "nope"}`, `config.headset.output: "nope" is not the id of a key`, false},
		{`{"output": "plain"}`, `config.headset.output: the key "plain" needs a status`, false},
		{`{"mix": "mic"}`, `config.headset.mix: "mic" is not the id of a dial`, false},
		{`{"mix": "level"}`, `config.headset.mix: the dial "level" needs a balance panel and a turn`, false},
		{`{"chat": "left"}`, `config.headset.chat: is only for "mix"`, false},
		{`{"mix": "mix", "chat": "up"}`, `config.headset.chat: must be "left" or "right"`, false},
		{`{"mic": ["mic"]}`, `config.headset.mic: needs "output"`, false},
		{`{"output": "headset", "mic": []}`, `config.headset.mic: must be a non-empty list`, false},
		{`{"output": "headset", "mic": "mic"}`, `config.headset.mic: must be a non-empty list`, false},
		{`{"output": "headset", "mic": ["mic", "mic"]}`, `config.headset.mic[1]: "mic" is in the list more than once`, false},
		{`{"output": "headset", "mic": ["headset"]}`, `config.headset.mic[0]: "headset" is the "output" key`, false},
		{`{"output": "headset", "mix": "mix", "mic": ["mix"]}`, `config.headset.mic[0]: "mix" is the "mix" dial`, false},
		{`{"output": "headset", "mic": ["mic", "plain"]}`, `config.headset.mic[1]: "plain" is a second key`, false},
		{`{"output": "headset", "mic": ["nope"]}`, `config.headset.mic[0]: "nope" is not the id of a key or a dial`, false},
		{`{"output": "headset", "mic": ["mic-level"]}`, `config.headset.mic: needs the mic key with the dials`, false},
		{`{"batteryLow": 20}`, `config.headset.batteryLow: is only for "output"`, false},
		{`{"output": "headset", "batteryLow": 101}`, `config.headset.batteryLow:`, false},
		{`{"output": "headset", "batteryLow": 10, "batteryCritical": 20}`, `config.headset.batteryCritical: 20 is more than batteryLow`, false},
		{`{"pauseMedia": true}`, `config.headset.pauseMedia: needs "output"`, true},
		{`{"output": "headset", "pauseMedia": true}`, `config.headset.pauseMedia: needs the media module`, false},
		{`{"output": "headset", "autoSwitch": {}}`, `config.headset.autoSwitch: needs "on", "off" or both`, false},
		{`{"output": "headset", "autoSwitch": {"on": 3}}`, `config.headset.autoSwitch.on:`, false},
		{`{"output": "headset", "autoSwitch": {"of": ["a"]}}`, `config.headset.autoSwitch.of: unknown field`, false},
	} {
		_, err := parse(c.section, c.media)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: %v, want %s...", c.section, err, c.want)
		}
	}
}

// The old "headset" objects of the keys and dials tell where they went.
func TestTheMovedFields(t *testing.T) {
	reg, err := module.NewRegistry(command.New(command.Options{}), New(Options{}))
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		`{"version": 2, "keys": [{"status": ["s"], "headset": {"role": "output"}}]}`:                        `config.keys[0].headset: moved; use "output": <the key's id> or "mic": [<the key's id>] in the "headset" section`,
		`{"version": 2, "dials": [{"panel": {"kind": "level", "label": "M"}, "headset": {"role": "mic"}}]}`: `config.dials[0].headset: moved; use "mic": [<the dial's id>] or "mix": <the dial's id> in the "headset" section`,
	} {
		if _, err := config.Parse([]byte(text), reg); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", text, err, want)
		}
	}
}

func TestStateOf(t *testing.T) {
	for _, c := range []struct {
		s    State
		want string
	}{
		{State{}, "none"},
		{State{Present: true, Battery: -1}, "off"},
		{State{Present: true, Connected: true, Battery: -1}, "on"},
		{State{Present: true, Connected: true, Battery: 66, Charge: ChargeCharging, Mic: MicMuted}, "on battery=66 charge=charging mic=muted"},
		{State{Present: true, Connected: true, Battery: 5, Charge: ChargePlugged, Mic: MicLive, Bluetooth: true}, "bluetooth battery=5 charge=plugged mic=live"},
		{State{Present: true, Connected: true, Battery: -1, Charge: ChargeBattery, Mix: ChatMix{Known: true, Game: 100, Chat: 30}}, "on charge=battery game=100 chat=30"},
	} {
		st := StateOf(c.s)
		got := st.Name
		for _, k := range []string{"battery", "charge", "mic", "game", "chat"} {
			if v, ok := st.Get(k); ok {
				got += " " + k + "=" + v
			}
		}
		if got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}

func TestMixPosition(t *testing.T) {
	for _, c := range []struct {
		m         ChatMix
		chatRight bool
		want      float64
	}{
		{ChatMix{Game: 100, Chat: 100}, false, 0},
		{ChatMix{Game: 100, Chat: 30}, false, -70},
		{ChatMix{Game: 30, Chat: 100}, false, 70},
		{ChatMix{Game: 100, Chat: 30}, true, 70},
		{ChatMix{Game: 100, Chat: -50}, false, -100},
	} {
		if got := MixPosition(c.m, c.chatRight); got != c.want {
			t.Errorf("%+v right=%v: %v, want %v", c.m, c.chatRight, got, c.want)
		}
	}
}

func TestBatteryLevels(t *testing.T) {
	sec := Section{BatteryLow: 25, BatteryCritical: 12}
	for _, c := range []struct {
		pct  int
		want view.BatteryLevel
	}{{100, view.BatteryOK}, {26, view.BatteryOK}, {25, view.BatteryLow}, {13, view.BatteryLow}, {12, view.BatteryCritical}, {0, view.BatteryCritical}} {
		if got := BatteryOf(State{Battery: c.pct}, sec).Level; got != c.want {
			t.Errorf("%d%%: level %d, want %d", c.pct, got, c.want)
		}
	}
	if !BatteryOf(State{Battery: 50, Charge: ChargeCharging}, sec).Charging {
		t.Error("not charging")
	}
}

// dongle is a fake dongle: the test tells the states.
type dongle struct {
	mu      sync.Mutex
	tell    func(State)
	chatMix bool
	watches int
}

func (d *dongle) Watch(_ context.Context, chatMix bool, tell func(State)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tell, d.chatMix = tell, chatMix
	d.watches++
}

// keySource is the fake source "key:<output>": the selected state of the
// output key.
type keySource struct {
	mu   sync.Mutex
	emit func(state.State)
}

func (k *keySource) Open(_ core.Env, emit func(state.State)) core.Handle {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.emit = emit
	return fakeHandle{}
}

type fakeHandle struct{}

func (fakeHandle) Refresh(done func()) {
	if done != nil {
		done()
	}
}
func (fakeHandle) Close() {}

// action is a fake action: it records its calls, and gives the result
// of its function.
type action struct {
	name string
	g    *rig
	res  func() core.Result
}

func (a action) Do(_ context.Context, _ core.Exec, args []string) core.Result {
	a.g.mu.Lock()
	a.g.calls = append(a.g.calls, strings.TrimSpace(a.name+" "+strings.Join(args, " ")))
	a.g.mu.Unlock()
	if a.res == nil {
		return core.Result{}
	}
	return a.res()
}

type rig struct {
	t     *testing.T
	h     *modtest.Host
	d     *dongle
	key   *keySource
	sec   Section
	mu    sync.Mutex
	calls []string
	// results are the results of the actions by name; none is success.
	results map[string]func() core.Result
}

// newRig mounts the module on a section, with fake actions of the
// audio and media modules, unless missing names them.
func newRig(t *testing.T, sec Section, missing ...string) *rig {
	t.Helper()
	g := &rig{t: t, h: modtest.New(t0), d: &dongle{}, key: &keySource{}, sec: sec, results: map[string]func() core.Result{}}
	t.Cleanup(g.h.Close)
	g.h.OnLoop(func() {
		g.h.Source(module.KeySource("headset").Name, g.key)
		for _, n := range []string{muteInput, unmuteInput, pausePlaying, resume, forgetPause, "switch"} {
			if !slices.Contains(missing, n) {
				name := n
				g.h.Action(name, action{name: name, g: g, res: func() core.Result {
					if r := g.results[name]; r != nil {
						return r()
					}
					return core.Result{}
				}})
			}
		}
	})
	g.h.Mount(New(Options{Dongle: g.d}), sec)
	return g
}

// tell tells the module a state of the dongle, and settles.
func (g *rig) tell(s State) {
	g.d.mu.Lock()
	tell := g.d.tell
	g.d.mu.Unlock()
	tell(s)
	g.h.Settle()
}

// setup tells the selected state of the output key, and settles.
func (g *rig) setup(name string) {
	g.key.mu.Lock()
	emit := g.key.emit
	g.key.mu.Unlock()
	emit(state.New(name))
	g.h.Settle()
}

func (g *rig) took() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.calls
	g.calls = nil
	return c
}

// logs gives the log lines but the plug of the dongle, and forgets
// them.
func (g *rig) logs() []string {
	var l []string
	g.h.OnLoop(func() {
		for _, line := range g.h.Logs() {
			if line != "headset: the dongle is there" {
				l = append(l, line)
			}
		}
	})
	return l
}

func on(mic MicSwitch) State {
	return State{Present: true, Connected: true, Battery: 66, Charge: ChargeBattery, Mic: mic, ModeKnown: true}
}

var off = State{Present: true, Battery: -1}

func micSection() Section {
	return Section{Output: "headset", Mic: []string{"mic", "mic-level"}, MicKey: "mic", BatteryLow: 25, BatteryCritical: 12}
}

// The source has no state until the dongle tells one, and then emits
// at each state of the dongle.
func TestTheSource(t *testing.T) {
	g := newRig(t, Section{})
	var seen []string
	ref := core.SourceRef{Name: Source}
	g.h.OnLoop(func() { g.h.Watch(ref, func(s state.State) { seen = append(seen, s.Name) }) })
	if len(seen) != 0 {
		t.Fatalf("a state before the dongle: %q", seen)
	}
	g.tell(State{})
	g.tell(off)
	g.tell(off)
	g.tell(on(MicLive))
	if want := []string{"none", "off", "off", "on"}; !slices.Equal(seen, want) {
		t.Errorf("states %q, want %q", seen, want)
	}
	var l []string
	g.h.OnLoop(func() { l = g.h.Logs() })
	if !slices.Equal(l, []string{"headset: the dongle is there"}) {
		t.Errorf("logs %q", l)
	}
	g.tell(State{})
	if l := g.logs(); !slices.Equal(l, []string{"headset: the dongle is gone"}) {
		t.Errorf("logs %q", l)
	}
	if g.d.chatMix {
		t.Error("ChatMix on with no mix dial")
	}
}

func TestTheMixDialAsksForChatMixAndAims(t *testing.T) {
	g := newRig(t, Section{Mix: "mix"})
	if !g.d.chatMix || g.d.watches != 1 {
		t.Fatalf("chatMix %v, watches %d", g.d.chatMix, g.d.watches)
	}
	s := on(MicLive)
	g.tell(s)
	s.Mix = ChatMix{Known: true, Game: 100, Chat: 30}
	g.tell(s)
	g.tell(s)
	s.Battery = 50
	g.tell(s)
	s.Mix.Chat = 100
	g.tell(s)
	var aims []modtest.Aim
	g.h.OnLoop(func() { aims = g.h.Aims() })
	if want := []modtest.Aim{{Dial: "mix", Target: -70}, {Dial: "mix", Target: 0}}; !slices.Equal(aims, want) {
		t.Errorf("aims %v, want %v", aims, want)
	}
}

// The switch on the headset mutes and unmutes the input while the
// headset is the active setup. A live switch at the start does nothing.
func TestTheSwitchMutesTheInput(t *testing.T) {
	g := newRig(t, micSection())
	g.setup("Arctis")
	g.tell(on(MicLive))
	g.tell(on(MicMuted))
	g.tell(on(MicMuted))
	g.tell(on(MicLive))
	if c := g.took(); !slices.Equal(c, []string{muteInput, unmuteInput}) {
		t.Errorf("calls %q", c)
	}
	want := []string{"headset: the headset switch muted the mic; mute the default input",
		"headset: the headset switch unmuted the mic; unmute the default input"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
	var refreshes []string
	g.h.OnLoop(func() { refreshes = g.h.Refreshes() })
	if want := []string{"mic", "mic-level", "mic", "mic-level"}; !slices.Equal(refreshes, want) {
		t.Errorf("refreshes %q, want %q", refreshes, want)
	}
}

// The mute rule needs only the output key: "mic" adds the faces and the
// guards of the mic slots.
func TestTheSwitchMutesWithNoMicSlots(t *testing.T) {
	g := newRig(t, Section{Output: "headset", BatteryLow: 25, BatteryCritical: 12})
	g.setup("Arctis")
	g.tell(on(MicLive))
	g.tell(on(MicMuted))
	g.tell(on(MicLive))
	if c := g.took(); !slices.Equal(c, []string{muteInput, unmuteInput}) {
		t.Errorf("calls %q", c)
	}
	g.setup("default")
	g.tell(on(MicMuted))
	g.setup("Arctis")
	if c := g.took(); !slices.Equal(c, []string{muteInput}) {
		t.Errorf("calls when the headset becomes active %q", c)
	}
	if u := (Section{Output: "headset"}).Uses(); !slices.Equal(u, []string{muteInput, unmuteInput}) {
		t.Errorf("uses %q", u)
	}
}

func TestTheSwitchDoesNothingWhileAnotherSetupIsActive(t *testing.T) {
	g := newRig(t, micSection())
	g.setup("default")
	g.tell(on(MicLive))
	g.tell(on(MicMuted))
	if c := g.took(); len(c) != 0 {
		t.Errorf("calls %q", c)
	}
	// The headset becomes the setup while the switch mutes: mute.
	g.setup("Arctis")
	if c := g.took(); !slices.Equal(c, []string{muteInput}) {
		t.Errorf("calls %q", c)
	}
	var redraws []string
	g.h.OnLoop(func() { redraws = g.h.Redraws() })
	if !slices.Equal(redraws, []string{"mic"}) {
		t.Errorf("redraws %q", redraws)
	}
}

func TestAFailedMuteWarnsTheMicKey(t *testing.T) {
	g := newRig(t, micSection())
	g.results[muteInput] = func() core.Result { return core.Result{Code: 1, Stderr: "no input"} }
	g.setup("Arctis")
	g.tell(on(MicLive))
	g.tell(on(MicMuted))
	want := []string{"headset: the headset switch muted the mic; mute the default input",
		"headset: cannot mute the default input: no input"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
}

func TestNoMuteActionOnlyLogs(t *testing.T) {
	g := newRig(t, micSection(), muteInput, unmuteInput)
	g.setup("Arctis")
	g.tell(on(MicLive))
	g.tell(on(MicMuted))
	want := []string{"headset: the headset switch muted the mic; cannot mute the default input on this system"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
}

func autoSection() Section {
	sec := micSection()
	sec.On = &core.ActionRef{Name: "switch", Args: []string{"Arctis"}}
	sec.Off = &core.ActionRef{Name: "switch", Args: []string{"Speakers"}}
	return sec
}

func TestTheAutoSwitch(t *testing.T) {
	g := newRig(t, autoSection())
	g.h.OnLoop(func() { g.h.SetFollowers(audioTopic, "speakers", "headset", "volume") })
	g.setup("default")
	// The first state is no change.
	g.tell(off)
	// A connect waits for the mode.
	connected := off
	connected.Connected = true
	g.tell(connected)
	if c := g.took(); len(c) != 0 {
		t.Fatalf("calls before the mode %q", c)
	}
	g.tell(on(MicLive))
	g.tell(off)
	// A connect in Bluetooth mode does not switch; its end does.
	bt := on(MicLive)
	bt.Bluetooth = true
	g.tell(bt)
	g.tell(on(MicLive))
	// The dongle goes and comes: no switch.
	g.tell(State{})
	g.tell(on(MicLive))
	want := []string{"switch Arctis", "switch Speakers", "switch Arctis"}
	if c := g.took(); !slices.Equal(c, want) {
		t.Errorf("calls %q, want %q", c, want)
	}
	logs := g.logs()
	for _, w := range []string{
		"headset: the headset turned on; switch the setup: switch Arctis",
		"headset: the headset turned off; switch the setup: switch Speakers",
		"headset: the headset left Bluetooth mode; switch the setup: switch Arctis",
	} {
		if !slices.Contains(logs, w) {
			t.Errorf("no log %q in %q", w, logs)
		}
	}
	var refreshes []string
	g.h.OnLoop(func() { refreshes = g.h.Refreshes() })
	if want := []string{"speakers", "headset", "volume", "headset", "mic", "mic-level"}; !slices.Equal(refreshes[:6], want) {
		t.Errorf("refreshes %q, want %q first", refreshes, want)
	}
}

func TestAFailedSwitchLogs(t *testing.T) {
	g := newRig(t, autoSection())
	g.results["switch"] = func() core.Result { return core.Result{Code: 1, Stderr: "no sink"} }
	g.tell(off)
	g.tell(on(MicLive))
	logs := g.logs()
	if !slices.Contains(logs, "headset: the switch: switch Arctis exited 1: no sink") {
		t.Errorf("logs %q", logs)
	}
}

func pauseSection() Section {
	sec := micSection()
	sec.PauseMedia = true
	return sec
}

func played(name string) func() core.Result {
	return func() core.Result {
		return core.Result{State: &state.State{Name: name, Values: map[string]string{"player": "spotify"}}}
	}
}

func TestBluetoothPausesAndTheReturnPlays(t *testing.T) {
	g := newRig(t, pauseSection())
	g.results[pausePlaying] = played("paused")
	g.results[resume] = played("playing")
	g.setup("Arctis")
	g.tell(on(MicLive))
	bt := on(MicLive)
	bt.Bluetooth = true
	g.tell(bt)
	g.tell(on(MicLive))
	if c := g.took(); !slices.Equal(c, []string{pausePlaying, resume}) {
		t.Errorf("calls %q", c)
	}
	want := []string{"headset: the headset went to Bluetooth mode; paused spotify",
		"headset: the headset is back; plays spotify again"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
}

func TestThePauseIsForgotten(t *testing.T) {
	g := newRig(t, pauseSection())
	g.results[forgetPause] = played("forgot")
	g.setup("Arctis")
	g.tell(on(MicLive))
	g.tell(off)
	g.setup("default")
	want := []string{"headset: the headset is off; tally forgets its pause of spotify",
		"headset: another setup is active; tally forgets its pause of spotify"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
	// Not the setup: no pause.
	bt := on(MicLive)
	bt.Bluetooth = true
	g.tell(on(MicLive))
	g.took()
	g.tell(bt)
	if c := g.took(); len(c) != 0 {
		t.Errorf("calls %q", c)
	}
	want = []string{"headset: the headset went to Bluetooth mode; the headset is not the active setup, so tally does not pause the player"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
}

func TestNoMediaModuleCannotPause(t *testing.T) {
	g := newRig(t, pauseSection(), pausePlaying, resume, forgetPause)
	g.setup("Arctis")
	g.tell(on(MicLive))
	bt := on(MicLive)
	bt.Bluetooth = true
	g.tell(bt)
	want := []string{"headset: the headset went to Bluetooth mode; cannot pause the player on this system"}
	if l := g.logs(); !slices.Equal(l, want) {
		t.Errorf("logs %q, want %q", l, want)
	}
}

func refusalOf(g *rig, slot string, p module.Press) *module.Refusal {
	var r *module.Refusal
	g.h.OnLoop(func() {
		for _, guard := range g.h.Guards(slot) {
			if r = guard(p); r != nil {
				return
			}
		}
	})
	return r
}

func TestTheGuards(t *testing.T) {
	g := newRig(t, micSection())
	press := func(slot string) *module.Refusal {
		return refusalOf(g, slot, module.Press{Slot: slot, Gesture: module.GesturePress})
	}
	// No data from the dongle: every press goes.
	for _, s := range []string{"mic", "mic-level", "headset"} {
		if r := press(s); r != nil {
			t.Errorf("%s with no dongle: %+v", s, r)
		}
	}
	g.setup("Arctis")
	g.tell(on(MicMuted))
	for _, s := range []string{"mic", "mic-level"} {
		r := press(s)
		if r == nil || r.Log != "the headset switch mutes the mic; push it on the headset" || r.FlashSlot != "mic" {
			t.Errorf("%s with the switch muted: %+v", s, r)
		}
	}
	if r := refusalOf(g, "mic", module.Press{Slot: "mic", Gesture: module.GestureLongPress}); r != nil {
		t.Errorf("a long press: %+v", r)
	}
	if r := press("headset"); r != nil {
		t.Errorf("the output key with the headset on: %+v", r)
	}
	g.tell(off)
	if r := press("headset"); r == nil || r.Log != "the headset is off; tally does not switch to it" {
		t.Errorf("the output key with the headset off: %+v", r)
	}
	if r := press("mic"); r != nil {
		t.Errorf("the mic with the headset off: %+v", r)
	}
	bt := on(MicLive)
	bt.Bluetooth = true
	g.tell(bt)
	if r := press("headset"); r == nil || r.Log != "the headset is in Bluetooth mode; tally does not switch to it" {
		t.Errorf("the output key in Bluetooth mode: %+v", r)
	}
	g.setup("default")
	g.tell(on(MicMuted))
	if r := press("mic"); r != nil {
		t.Errorf("the mic while another setup is active: %+v", r)
	}
}

func icon(name string) *theme.Icon {
	i, _ := theme.IconOf(name)
	return &i
}

func iconName(i *theme.Icon) string {
	for _, n := range []string{"mic", "mic-off", "headset", "headset-off", "speaker"} {
		if i != nil && *i == *icon(n) {
			return n
		}
	}
	return ""
}

func TestTheOutputFaces(t *testing.T) {
	ic := newIcons()
	sec := micSection()
	base := view.Face{Icon: icon("headset"), Label: "Headset", Tone: "idle"}
	muted := base
	muted.Icon, muted.Sub, muted.Tone = icon("headset-off"), "Muted", "alert"
	hs := State{Present: true, Connected: true, Battery: 66, Charge: ChargeBattery}
	if f := ic.outputFace(muted, "Arctis muted", base, hs, sec); f.Tone != "alert" || f.Sub != "Muted" || f.Badge != view.BadgeBattery || f.Battery.Percent != 66 {
		t.Errorf("muted output: %+v", f)
	}
	bt := hs
	bt.Bluetooth = true
	if f := ic.outputFace(base, "default", base, bt, sec); f.Tone != "bluetooth-idle" || f.Sub != "Bluetooth" || f.Badge != view.BadgeBluetooth {
		t.Errorf("Bluetooth, not active: %+v", f)
	}
	if f := ic.outputFace(muted, "Arctis muted", base, bt, sec); f.Tone != "bluetooth" || iconName(f.Icon) != "headset" {
		t.Errorf("Bluetooth, active: %+v", f)
	}
	if f := ic.outputFace(muted, "Arctis muted", base, State{}, sec); f != muted {
		t.Errorf("no dongle: %+v", f)
	}
	if f := ic.outputFace(base, "", base, State{Present: true, Connected: true, Battery: -1}, sec); f.Badge != view.BadgeNone {
		t.Errorf("battery not known: %+v", f)
	}
	blink := muted
	blink.Blink = true
	if f := ic.outputFace(blink, "Arctis muted", base, hs, sec); !f.Blink {
		t.Errorf("a blinking state with the battery: %+v", f)
	}
	if f := ic.outputFace(blink, "Arctis muted", base, bt, sec); f.Blink {
		t.Errorf("Bluetooth blinks: %+v", f)
	}
	if f := ic.outputFace(blink, "Arctis muted", base, off, sec); f.Blink || f.Sub != "Off" || f.Tone != "dim" || iconName(f.Icon) != "headset-off" {
		t.Errorf("off: %+v", f)
	}
	if f := ic.headsetOffHint(base); !f.Warn || f.Reason != "Headset off" || iconName(f.Icon) != "headset-off" || f.Label != "Headset" {
		t.Errorf("the hint off: %+v", f)
	}
	if f := ic.bluetoothHint(base); !f.Warn || f.Reason != "Bluetooth" || f.Badge != view.BadgeBluetooth {
		t.Errorf("the hint Bluetooth: %+v", f)
	}
}

// The headset faces of the mic key come over the faces of the modules
// before it, such as NO MIC: over is the face with them, base the face
// of the state.
func TestTheMicFaces(t *testing.T) {
	ic := newIcons()
	live := view.Face{Icon: icon("mic"), Label: "Mic", Sub: "Live", Tone: "live"}
	noMic := view.Face{Icon: icon("mic-off"), Label: "Mic", Sub: "No mic", Tone: "dim"}
	on := State{Present: true, Connected: true, Battery: 66, Mic: MicLive}
	with := func(f func(*State)) State { s := on; f(&s); return s }
	type want struct {
		tone, sub, icon string
		badge           view.BadgeKind
	}
	for _, c := range []struct {
		name   string
		over   view.Face
		hs     State
		active bool
		want   want
	}{
		{"live", live, on, true, want{"live", "Live", "mic", view.BadgeNone}},
		{"muted on the headset", live, with(func(s *State) { s.Mic = MicMuted }), true, want{"alert", "Headset", "mic-off", view.BadgeHeadset}},
		{"Bluetooth", live, with(func(s *State) { s.Bluetooth = true }), true, want{"bluetooth", "Bluetooth", "mic", view.BadgeBluetooth}},
		{"Bluetooth, not the setup", live, with(func(s *State) { s.Bluetooth = true }), false, want{"live", "Live", "mic", view.BadgeNone}},
		{"the headset off", live, off, true, want{"dim", "No mic", "mic-off", view.BadgeNone}},
		{"no dongle", live, State{}, true, want{"live", "Live", "mic", view.BadgeNone}},
		{"NO MIC, the headset live", noMic, on, true, want{"dim", "No mic", "mic-off", view.BadgeNone}},
		{"NO MIC, but the switch mutes", noMic, with(func(s *State) { s.Mic = MicMuted }), true, want{"alert", "Headset", "mic-off", view.BadgeHeadset}},
		{"NO MIC, Bluetooth", noMic, with(func(s *State) { s.Bluetooth = true }), true, want{"bluetooth", "Bluetooth", "mic", view.BadgeBluetooth}},
	} {
		f := ic.micFace(c.over, live, c.hs, c.active)
		if got := (want{f.Tone, f.Sub, iconName(f.Icon), f.Badge}); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	blink := live
	blink.Blink = true
	if f := ic.micFace(blink, blink, off, true); f.Blink {
		t.Errorf("no mic blinks: %+v", f)
	}
	if f := ic.pressOnHeadset(blink); f.Blink || !f.Warn || f.Reason != "Press on headset" || iconName(f.Icon) != "headset" || f.Label != "Mic" {
		t.Errorf("press on headset: %+v", f)
	}
}

// The overlays follow the source, so the keys draw at each state.
func TestTheOverlays(t *testing.T) {
	g := newRig(t, micSection())
	g.h.OnLoop(func() {
		for _, s := range []string{"headset", "mic"} {
			o := g.h.Overlays(s)
			if len(o) != 1 || len(o[0].Follows) != 1 || o[0].Follows[0].Name != Source || o[0].Key == nil {
				t.Errorf("%s: overlays %+v", s, o)
			}
		}
		if o := g.h.Overlays("mic-level"); len(o) != 0 {
			t.Errorf("the mic dial has overlays: %+v", o)
		}
	})
}

// A section that names nothing mounts with no overlay and no guard, and
// with no dongle (the AV deck) the module is quiet.
func TestNoDongle(t *testing.T) {
	h := modtest.New(t0)
	t.Cleanup(h.Close)
	h.Mount(New(Options{}), Section{})
	h.Advance(time.Hour)
	var logs []string
	h.OnLoop(func() { logs = h.Logs() })
	if len(logs) != 0 {
		t.Errorf("logs %q", logs)
	}
}
