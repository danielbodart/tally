// Package headset is the headset module: a wireless headset through its
// USB dongle (on Linux, the SteelSeries Arctis Nova 3X; see Linux). It
// gives:
//
//   - the source "headset": "none" with no dongle, "off" while the
//     headset is off, "on" on the dongle's link, or "bluetooth". The
//     fields are "battery" (percent), "charge" (charging, plugged or
//     battery), "mic" (live or muted: the mute switch), and "game" and
//     "chat" (the ChatMix wheel), each when the headset told it.
//   - the section "headset": it names the slots by id. "output" is the
//     key of the headset's audio setup: its status tells if the headset
//     is the active setup. "mic" are the mic key and the mic dials.
//     "mix" is the balance dial that the ChatMix wheel turns.
//     "pauseMedia" and "autoSwitch" are rules. See the README.
//   - the overlays of the output key (the battery, OFF, BLUETOOTH) and
//     of the mic key (HEADSET, BLUETOOTH, NO MIC), and the guards of
//     their presses (PRESS ON HEADSET, HEADSET OFF, BLUETOOTH).
//
// The rules link to other modules by name only: the switch mutes the
// input with "audio.mute-input" and "audio.unmute-input"; pauseMedia
// runs "media.pause-playing", "media.resume" and "media.forget-pause";
// the auto switch fires nothing, but refreshes the slots that follow
// the topic "audio".
//
// A dongle that is not there is a state ("none"), never an error. The
// module mounts only when the config has its section or uses its
// source.
package headset

import (
	"context"
	"slices"
	"strconv"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The names of the module, and the names of other modules that it
// uses.
const (
	Name   = "headset"
	Source = "headset"

	muteInput    = "audio.mute-input"
	unmuteInput  = "audio.unmute-input"
	audioTopic   = "audio"
	pausePlaying = "media.pause-playing"
	resume       = "media.resume"
	forgetPause  = "media.forget-pause"
)

// The default battery percents of the section.
const (
	DefaultBatteryLow      = 25
	DefaultBatteryCritical = 12
)

// MicSwitch is the state of the mute switch of the headset's mic.
type MicSwitch int

const (
	// MicUnknown: the headset did not tell, or it is off.
	MicUnknown MicSwitch = iota
	// MicLive: the switch is open; the mic sends sound.
	MicLive
	// MicMuted: the switch mutes the mic.
	MicMuted
)

// Charge tells how the headset gets its power.
type Charge int

const (
	ChargeUnknown Charge = iota
	// ChargeCharging: on a cable, and the battery charges.
	ChargeCharging
	// ChargePlugged: on a cable, and the battery does not charge (full).
	ChargePlugged
	// ChargeBattery: on its battery.
	ChargeBattery
)

// State is the state of the headset and of its dongle. The zero value
// is no dongle.
type State struct {
	// Present tells that the dongle is there and the driver can read it.
	Present bool
	// Connected tells that the headset is on and linked to the dongle.
	Connected bool
	// Battery is the charge in percent, 0..100, or -1 when not known.
	Battery int
	Charge  Charge
	Mic     MicSwitch
	// Bluetooth tells that the headset plays its Bluetooth link, not the
	// dongle. The mic of the dongle then sends no sound.
	Bluetooth bool
	// ModeKnown tells that the headset told its audio mode (dongle or
	// Bluetooth) since it connected. Until then, Bluetooth is false but
	// not known.
	ModeKnown bool
	// Mix is the last position of the ChatMix wheel, from a move of the
	// wheel in ChatMix mode. It is not known until such a move.
	Mix ChatMix
}

// ChatMix is a position of the ChatMix wheel: the level of the game (the
// music) and of the chat, in percent. In the middle both are 100;
// toward one end the chat goes down to 0, toward the other end the game.
type ChatMix struct {
	// Known tells that the wheel sent a position.
	Known      bool
	Game, Chat int
}

// Dongle is the driver: one headset dongle.
type Dongle interface {
	// Watch calls tell with the state at the start and at each change,
	// from any goroutine, until ctx ends. It returns at once. While the
	// dongle is not there, the state is the zero State, and the driver
	// looks for it again, quietly. With chatMix, the driver turns the
	// software ChatMix of the dongle on, so that the wheel tells its
	// position.
	Watch(ctx context.Context, chatMix bool, tell func(State))
}

// Options are the drivers. A nil Dongle gives no state.
type Options struct {
	Dongle Dongle
}

// Section is the parsed "headset" section.
type Section struct {
	// Output is the id of the output key, or "".
	Output string
	// Mic are the ids of the mic key and the mic dials, in the order of
	// the config. MicKey is the key among them, or "".
	Mic    []string
	MicKey string
	// Mix is the id of the dial that the ChatMix wheel turns, or "".
	// ChatRight tells that the chat is the right side of its balance.
	Mix       string
	ChatRight bool
	// BatteryLow and BatteryCritical are percents: at or below them,
	// the battery of the output key shows amber or red.
	BatteryLow, BatteryCritical int
	// PauseMedia pauses the player when the headset goes to Bluetooth
	// mode, and plays it again when it comes back.
	PauseMedia bool
	// On and Off are the actions of the auto switch, or nil.
	On, Off *core.ActionRef
}

// Uses gives the names of the other modules that the section uses.
func (s Section) Uses() []string {
	var out []string
	for _, a := range []*core.ActionRef{s.On, s.Off} {
		if a != nil {
			out = append(out, a.Names()...)
		}
	}
	if len(s.Mic) > 0 {
		out = append(out, muteInput, unmuteInput)
	}
	if s.PauseMedia {
		out = append(out, pausePlaying, resume, forgetPause)
	}
	return out
}

// New gives the headset module.
func New(o Options) module.Module { return &mod{o: o, icons: newIcons()} }

type mod struct {
	o     Options
	icons icons
}

// icons are the built-in icons of the faces: one pointer each, so equal
// faces compare equal.
type icons struct {
	headset, headsetOff, mic, micOff *theme.Icon
}

func newIcons() icons {
	of := func(name string) *theme.Icon {
		i, _ := theme.IconOf(name)
		return &i
	}
	return icons{of("headset"), of("headset-off"), of("mic"), of("mic-off")}
}

func (*mod) Name() string { return Name }

func (*mod) Provides() module.Provides { return module.Provides{Sources: []string{Source}} }

// Moved are the old fields of the keys and dials, and where they went.
var Moved = map[string]string{
	"key.headset":  `"output": <the key's id> or "mic": [<the key's id>] in the "headset" section`,
	"dial.headset": `"mic": [<the dial's id>] or "mix": <the dial's id> in the "headset" section`,
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Moved: Moved}
}

// check reads the "headset" section.
func check(o *jsonx.Object, env module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.headset"
	o = jsonx.Obj(o, path, "output", "mic", "mix", "chat", "batteryLow", "batteryCritical", "pauseMedia", "autoSwitch")
	sec := Section{BatteryLow: DefaultBatteryLow, BatteryCritical: DefaultBatteryCritical}
	if v := o.Get("output"); jsonx.Defined(v) {
		p := path + ".output"
		sec.Output = nonEmpty(v, p)
		if !env.HasKey(sec.Output) {
			jsonx.Fail(p, quote(sec.Output)+" is not the id of a key")
		}
		if _, ok := env.KeyStatus(sec.Output); !ok {
			jsonx.Fail(p, "the key "+quote(sec.Output)+" needs a status: its state tells if the headset is the active setup")
		}
	}
	if v := o.Get("mix"); jsonx.Defined(v) {
		p := path + ".mix"
		sec.Mix = nonEmpty(v, p)
		if !env.HasDial(sec.Mix) {
			jsonx.Fail(p, quote(sec.Mix)+" is not the id of a dial")
		}
		if !env.DialAims(sec.Mix) {
			jsonx.Fail(p, "the dial "+quote(sec.Mix)+" needs a balance panel and a turn: tally turns the dial to the position of the wheel")
		}
	}
	if v := o.Get("chat"); jsonx.Defined(v) {
		p := path + ".chat"
		if sec.Mix == "" {
			jsonx.Fail(p, `is only for "mix"`)
		}
		switch v {
		case "left":
		case "right":
			sec.ChatRight = true
		default:
			jsonx.Fail(p, `must be "left" or "right"`)
		}
	}
	if v := o.Get("mic"); jsonx.Defined(v) {
		sec.Mic, sec.MicKey = mics(v, path+".mic", sec, env)
	}
	for _, f := range []string{"batteryLow", "batteryCritical"} {
		if o.Has(f) && sec.Output == "" {
			jsonx.Fail(path+"."+f, `is only for "output": the output key shows the battery`)
		}
	}
	if l := o.Get("batteryLow"); jsonx.Defined(l) {
		sec.BatteryLow = percent(l, path+".batteryLow")
	}
	if c := o.Get("batteryCritical"); jsonx.Defined(c) {
		sec.BatteryCritical = percent(c, path+".batteryCritical")
	}
	if sec.BatteryCritical > sec.BatteryLow {
		jsonx.Fail(path+".batteryCritical", strconv.Itoa(sec.BatteryCritical)+" is more than batteryLow: it must be from 0 to "+strconv.Itoa(sec.BatteryLow))
	}
	if v := o.Get("pauseMedia"); jsonx.Defined(v) {
		p := path + ".pauseMedia"
		sec.PauseMedia = jsonx.Bool(v, p)
		switch {
		case !sec.PauseMedia:
		case sec.Output == "":
			jsonx.Fail(p, `needs "output": tally pauses the player only while the headset is the active setup`)
		case !env.HasAction(pausePlaying):
			jsonx.Fail(p, "needs the media module, and this tally has none")
		}
	}
	if v := o.Get("autoSwitch"); jsonx.Defined(v) {
		p := path + ".autoSwitch"
		ao := jsonx.Obj(v, p, "on", "off")
		for _, f := range []struct {
			name string
			to   **core.ActionRef
		}{{"on", &sec.On}, {"off", &sec.Off}} {
			if a := ao.Get(f.name); jsonx.Defined(a) {
				ref := env.Action(a, p+"."+f.name)
				*f.to = &ref
			}
		}
		if sec.On == nil && sec.Off == nil {
			jsonx.Fail(p, `needs "on", "off" or both: the action that tally runs when the headset turns on or off`)
		}
	}
	return sec, nil
}

// mics reads the "mic" list: the ids of one key and of dials. A dial
// needs the key, which shows why a press of the dial does nothing.
func mics(v any, path string, sec Section, env module.CheckEnv) (ids []string, key string) {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		jsonx.Fail(path, `must be a non-empty list of the ids of the mic key and the mic dials, such as ["mic", "mic-level"]`)
	}
	if sec.Output == "" {
		jsonx.Fail(path, `needs "output": the switch on the headset wins only while the headset is the active setup`)
	}
	dials := false
	for i, v := range l {
		p := path + "[" + strconv.Itoa(i) + "]"
		id := nonEmpty(v, p)
		switch {
		case slices.Contains(ids, id):
			jsonx.Fail(p, quote(id)+" is in the list more than once")
		case id == sec.Output:
			jsonx.Fail(p, quote(id)+` is the "output" key`)
		case id == sec.Mix:
			jsonx.Fail(p, quote(id)+` is the "mix" dial`)
		case env.HasKey(id):
			if key != "" {
				jsonx.Fail(p, quote(id)+" is a second key: the list has one mic key")
			}
			key = id
		case env.HasDial(id):
			dials = true
		default:
			jsonx.Fail(p, quote(id)+" is not the id of a key or a dial")
		}
		ids = append(ids, id)
	}
	if dials && key == "" {
		jsonx.Fail(path, "needs the mic key with the dials: the key shows why a press of a dial does nothing")
	}
	return ids, key
}

// nonEmpty reads the id of a key or a dial. The empty id names no slot.
func nonEmpty(v any, path string) string {
	id := jsonx.Str(v, path)
	if id == "" {
		jsonx.Fail(path, `must be the id of a key or a dial, such as "mic"; "" is no id`)
	}
	return id
}

func percent(v any, path string) int { return jsonx.Whole(v, path, 0, 100, "percent") }

func quote(s string) string { return `"` + s + `"` }

// sourceRef is the ref of the module's source.
var sourceRef = core.SourceRef{Name: Source}

func (m *mod) Mount(h module.Host, parsed any) func() {
	sec, _ := parsed.(Section)
	r := &rules{h: h, sec: sec, icons: m.icons, emits: map[int]func(state.State){}}
	h.Source(Source, source{r})
	follows := []core.SourceRef{sourceRef}
	if sec.Output != "" {
		h.Overlay(sec.Output, module.Overlay{Follows: follows, Key: func(f view.Face, c module.Ctx) view.Face {
			return r.icons.outputFace(f, c.Selected, c.Base, r.now, sec)
		}})
		h.Guard(sec.Output, r.outputGuard)
		h.Watch(module.KeySource(sec.Output), r.outputState)
	}
	if sec.MicKey != "" {
		h.Overlay(sec.MicKey, module.Overlay{Follows: follows, Key: func(f view.Face, c module.Ctx) view.Face {
			return r.icons.micFace(f, c.Face(c.State), r.now, r.active)
		}})
	}
	for _, slot := range sec.Mic {
		h.Guard(slot, r.micGuard)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if m.o.Dongle != nil {
		m.o.Dongle.Watch(ctx, sec.Mix != "", func(s State) { h.Post(func() { r.headset(s) }) })
	}
	return cancel
}

// rules is the module on one host: the state of the headset and the
// rules. It is the loop's.
type rules struct {
	h     module.Host
	sec   Section
	icons icons

	// has tells that the driver told a state; now is the newest.
	has bool
	now State
	// last is the last known position of the switch: never MicUnknown
	// after the first known one.
	last MicSwitch
	// active tells that the output key's state picks the headset's
	// setup: a state other than "default".
	active bool
	// connecting tells that the headset connected while tally ran, and
	// did not tell its mode yet: the auto switch then waits for the
	// mode.
	connecting bool

	emits map[int]func(state.State)
	next  int

	// queue are the calls of the media actions that wait, in the order
	// of the rules; busy tells that one runs. The actions run off the
	// loop, so the rules run one at a time: a forget after a pause
	// comes after it, and drops its hold.
	queue []mediaCall
	busy  bool
}

// mediaCall is a call of a media action and what to do with its result.
type mediaCall struct {
	name string
	then func(core.Result)
}

// media runs the media action name after the calls before it, and then
// then on the loop.
func (r *rules) media(name string, then func(core.Result)) {
	r.queue = append(r.queue, mediaCall{name, then})
	if !r.busy {
		r.nextMedia()
	}
}

func (r *rules) nextMedia() {
	if len(r.queue) == 0 {
		r.busy = false
		return
	}
	c := r.queue[0]
	r.queue = r.queue[1:]
	r.busy = true
	r.h.Do(core.ActionRef{Name: c.name}, func(res core.Result) {
		c.then(res)
		r.nextMedia()
	})
}

// onDongle tells that the headset is on and plays the dongle's link.
func onDongle(s State) bool { return s.Present && s.Connected && !s.Bluetooth }

// usable tells that the headset is on, plays the dongle's link, and
// told its mode since it connected.
func usable(s State) bool { return onDongle(s) && s.ModeKnown }

// headset takes a new state of the driver, on the loop.
//
// While the headset is the active setup, the switch on the headset wins
// over the mic key: a mute of the switch mutes the default input, an
// unmute unmutes it, also after a mute from the deck. tally acts only on
// a change of the switch that it sees: a headset that comes on with the
// switch open does not unmute the input.
func (r *rules) headset(s State) {
	h, sec := r.h, r.sec
	prev := r.now
	r.now, r.has = s, true
	if s.Mic != MicUnknown {
		last := r.last
		r.last = s.Mic
		if r.active && len(sec.Mic) > 0 {
			switch {
			case s.Mic == MicMuted && last != MicMuted:
				r.setMute(true, "the headset switch muted the mic")
			case s.Mic == MicLive && last == MicMuted:
				r.setMute(false, "the headset switch unmuted the mic")
			}
		}
	}
	if sec.Mix != "" && s.Mix.Known && s.Mix != prev.Mix {
		h.Aim(sec.Mix, MixPosition(s.Mix, sec.ChatRight))
	}
	if sec.PauseMedia {
		switch {
		case onDongle(prev) && s.Present && s.Connected && s.Bluetooth:
			r.pause("the headset went to Bluetooth mode")
		case prev.Present && prev.Connected && prev.Bluetooth && onDongle(s):
			r.resume()
		case prev.Connected && !s.Connected:
			r.forget("the headset is off")
		}
	}
	if sec.On != nil || sec.Off != nil {
		r.autoSwitchAt(prev, s)
	}
	if prev.Present != s.Present {
		if s.Present {
			h.Log("headset: the dongle is there")
		} else {
			h.Log("headset: the dongle is gone")
		}
	}
	st := StateOf(s)
	for _, id := range sortedKeys(r.emits) {
		r.emits[id](st)
	}
}

// outputState takes the state of the output key: it tells if the
// headset is the active setup.
func (r *rules) outputState(s state.State) {
	active := s.Name != "" && s.Name != "default"
	if active == r.active {
		return
	}
	r.active = active
	if !active && r.sec.PauseMedia {
		r.forget("another setup is active")
	}
	if active && r.now.Mic == MicMuted && len(r.sec.Mic) > 0 {
		r.setMute(true, "the headset is the active setup, and its switch mutes the mic")
	}
	if r.sec.MicKey != "" {
		r.h.Redraw(r.sec.MicKey)
	}
}

// autoSwitchAt runs the actions of the auto switch at a change of the
// headset. "on" runs when the headset becomes usable: after a connect,
// once the mode is known and is not Bluetooth; or when Bluetooth mode
// ends while it is connected. A connect in Bluetooth mode does not
// switch. "off" runs when the headset leaves the connected state, in
// any mode. The first state of the dongle, and a plug or unplug, are no
// change. "on" runs also when the headset is already the active setup:
// the action does nothing then.
func (r *rules) autoSwitchAt(prev, s State) {
	if !prev.Present || !s.Present {
		r.connecting = false
		return
	}
	if !prev.Connected && s.Connected {
		r.connecting = true
	}
	switch {
	case prev.Connected && !s.Connected:
		r.connecting = false
		if r.sec.Off != nil {
			r.autoSwitch(*r.sec.Off, "the headset turned off")
		}
	case usable(s) && r.connecting:
		if r.sec.On != nil {
			r.autoSwitch(*r.sec.On, "the headset turned on")
		}
	case usable(s) && prev.Connected && prev.ModeKnown && prev.Bluetooth:
		if r.sec.On != nil {
			r.autoSwitch(*r.sec.On, "the headset left Bluetooth mode")
		}
	}
	// A connect counts only until its mode is known.
	if s.ModeKnown {
		r.connecting = false
	}
}

// autoSwitch runs an action of the auto switch, and then the status of
// each slot that follows the audio topic or that the section names. A
// failure shows on the output key.
func (r *rules) autoSwitch(a core.ActionRef, why string) {
	h := r.h
	h.Log("headset: " + why + "; switch the setup: " + show(a))
	h.Do(a, func(res core.Result) {
		for _, l := range module.Failures("headset: the switch", res) {
			h.Log(l)
		}
		if res.Failed() && r.sec.Output != "" {
			h.Warn(r.sec.Output)
		}
		slots := h.Followers(audioTopic)
		if r.sec.Output != "" {
			slots = append(slots, r.sec.Output)
		}
		h.Refresh(append(slots, r.sec.Mic...)...)
	})
}

// show gives an action for the log: a command as a shell shows it.
func show(a core.ActionRef) string {
	switch a.Name {
	case core.ExecAction:
		return core.Show(a.Args)
	case core.All, core.Then, core.WaitFor:
		return a.Name
	}
	if len(a.Args) == 0 {
		return a.Name
	}
	return a.Name + " " + core.Show(a.Args)
}

// setMute mutes or unmutes the default input with the audio module's
// action, and then runs the status of the mic slots again. A failure
// shows on the mic key. On a system with no such action, it only logs.
func (r *rules) setMute(muted bool, why string) {
	word, action := "unmute", unmuteInput
	if muted {
		word, action = "mute", muteInput
	}
	h := r.h
	h.Do(core.ActionRef{Name: action}, func(res core.Result) {
		if res.Missing {
			h.Log("headset: " + why + "; cannot " + word + " the default input on this system")
			return
		}
		h.Log("headset: " + why + "; " + word + " the default input")
		if res.Failed() {
			h.Log("headset: cannot " + word + " the default input: " + res.Stderr)
			if r.sec.MicKey != "" {
				h.Warn(r.sec.MicKey)
			}
		}
		h.Refresh(r.sec.Mic...)
	})
}

// pause pauses the active player if it plays, while the headset is the
// active setup, with the media module's action. The media module holds
// the pause, and drops it when it does not hold.
func (r *rules) pause(why string) {
	h := r.h
	if !r.active {
		h.Log("headset: " + why + "; the headset is not the active setup, so tally does not pause the player")
		return
	}
	r.media(pausePlaying, func(res core.Result) {
		player, name := playerOf(res)
		switch {
		case res.Missing:
			h.Log("headset: " + why + "; cannot pause the player on this system")
		case res.Failed():
			h.Log("headset: " + why + "; cannot pause the player: " + res.Stderr)
		case name == "paused":
			h.Log("headset: " + why + "; paused " + player)
		default:
			h.Log("headset: " + why + "; nothing plays")
		}
	})
}

// resume plays the player that the pause paused, if the headset is the
// active setup and the pause still holds. Else it drops the pause.
func (r *rules) resume() {
	h := r.h
	if !r.active {
		r.forget("")
		return
	}
	r.media(resume, func(res core.Result) {
		player, name := playerOf(res)
		switch {
		case res.Missing:
		case res.Failed():
			h.Log("headset: the headset is back; cannot play " + player + ": " + res.Stderr)
		case name == "playing":
			h.Log("headset: the headset is back; plays " + player + " again")
		case name == "gone":
			h.Log("headset: the headset is back; the pause of " + player + " does not hold, so tally does not play it")
		}
	})
}

// forget drops the pause, and logs why when there was one. why "" logs
// nothing.
func (r *rules) forget(why string) {
	h := r.h
	r.media(forgetPause, func(res core.Result) {
		if player, name := playerOf(res); why != "" && name == "forgot" {
			h.Log("headset: " + why + "; tally forgets its pause of " + player)
		}
	})
}

// playerOf gives the player and the state name of the result of a media
// action.
func playerOf(r core.Result) (player, name string) {
	if r.State == nil {
		return "", ""
	}
	player, _ = r.State.Get("player")
	return player, r.State.Name
}

// micLocked tells that a press must not change the mute of the mic: the
// headset is the active setup and its switch mutes the mic.
func (r *rules) micLocked() bool {
	s := r.now
	return r.active && s.Present && s.Connected && s.Mic == MicMuted
}

// micGuard refuses a press of a mic slot while the switch mutes the
// mic: the mic key flashes PRESS ON HEADSET.
func (r *rules) micGuard(p module.Press) *module.Refusal {
	if p.Gesture != module.GesturePress || !r.micLocked() {
		return nil
	}
	return &module.Refusal{
		Log:       "the headset switch mutes the mic; push it on the headset",
		FlashSlot: r.sec.MicKey,
		Face:      func(_ view.Face, c module.Ctx) view.Face { return r.icons.pressOnHeadset(c.Face(c.State)) },
	}
}

// outputGuard refuses a press of the output key when the dongle tells
// that a switch to the headset cannot work: the headset is off (HEADSET
// OFF), or it plays its Bluetooth link (BLUETOOTH). With no data from
// the dongle, the press switches, so a fault of the dongle does not
// stop the switch.
func (r *rules) outputGuard(p module.Press) *module.Refusal {
	s := r.now
	switch {
	case p.Gesture != module.GesturePress || !s.Present:
		return nil
	case !s.Connected:
		return &module.Refusal{Log: "the headset is off; tally does not switch to it",
			Face: func(f view.Face, _ module.Ctx) view.Face { return r.icons.headsetOffHint(f) }}
	case s.Bluetooth:
		return &module.Refusal{Log: "the headset is in Bluetooth mode; tally does not switch to it",
			Face: func(f view.Face, _ module.Ctx) view.Face { return r.icons.bluetoothHint(f) }}
	}
	return nil
}

// MixPosition gives the balance position of a ChatMix position: the
// chat is the left side (or the right side with chatRight), and the
// game the other side. 100/100 is 0, the centre. A side at 30 % is a
// position of -70 for the left side, or 70 for the right side, as the
// balance panel reads them.
func MixPosition(m ChatMix, chatRight bool) float64 {
	left, right := m.Chat, m.Game
	if chatRight {
		left, right = right, left
	}
	return float64(max(-100, min(100, left-right)))
}

// StateOf gives the state of the source.
func StateOf(s State) state.State {
	switch {
	case !s.Present:
		return state.New("none")
	case !s.Connected:
		return state.New("off")
	}
	name := "on"
	if s.Bluetooth {
		name = "bluetooth"
	}
	var kv []string
	if s.Battery >= 0 {
		kv = append(kv, "battery", strconv.Itoa(s.Battery))
	}
	switch s.Charge {
	case ChargeCharging:
		kv = append(kv, "charge", "charging")
	case ChargePlugged:
		kv = append(kv, "charge", "plugged")
	case ChargeBattery:
		kv = append(kv, "charge", "battery")
	}
	switch s.Mic {
	case MicLive:
		kv = append(kv, "mic", "live")
	case MicMuted:
		kv = append(kv, "mic", "muted")
	}
	if s.Mix.Known {
		kv = append(kv, "game", strconv.Itoa(s.Mix.Game), "chat", strconv.Itoa(s.Mix.Chat))
	}
	return state.New(name, kv...)
}

func sortedKeys[T any](m map[int]T) []int {
	out := make([]int, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// source is the source "headset". It has no state until the driver
// tells one. It emits at each state of the driver, so the overlays
// that follow it draw at each one.
type source struct{ r *rules }

func (s source) Open(_ core.Env, emit func(state.State)) core.Handle {
	r := s.r
	id := r.next
	r.next++
	r.emits[id] = emit
	refresh := func() {
		if r.has {
			emit(StateOf(r.now))
		}
	}
	refresh()
	return &handle{h: r.h, refresh: refresh, close: func() { delete(r.emits, id) }}
}

// handle is an open source. A refresh emits what the module knows: the
// driver pushes each change.
type handle struct {
	h       module.Host
	refresh func()
	close   func()
}

func (h *handle) Refresh(done func()) {
	h.refresh()
	if done != nil {
		// The emit posts; done comes after it.
		h.h.Post(done)
	}
}

func (h *handle) Close() { h.close() }

// outputFace is the face of the output key over f. Without the dongle,
// it is f. With the headset off, it is dim with the word OFF. In
// Bluetooth mode, it is blue with the word BLUETOOTH and the Bluetooth
// rune: blue and dark text when the setup is active (selected is a
// state other than "default"), dark blue when not. Else it is f with
// the battery: a badge in the corner, and the percent after the state
// word.
func (ic icons) outputFace(f view.Face, selected string, base view.Face, hs State, sec Section) view.Face {
	switch {
	case !hs.Present:
	case !hs.Connected:
		f.Tone, f.Icon, f.Sub, f.Blink = "dim", ic.headsetOff, "Off", false
	case hs.Bluetooth:
		f.Tone, f.Sub, f.Badge, f.Blink = "bluetooth-idle", "Bluetooth", view.BadgeBluetooth, false
		if selected != "" && selected != "default" {
			f.Tone = "bluetooth"
		}
		// The icon of the key, not the icon of a state such as a muted
		// output: the output of the dongle does not play.
		if base.Icon != nil {
			f.Icon = base.Icon
		}
	case hs.Battery >= 0:
		f.Badge = view.BadgeBattery
		f.Battery = BatteryOf(hs, sec)
	}
	return f
}

// BatteryOf gives the battery of the headset, with the levels of the
// section.
func BatteryOf(hs State, sec Section) view.Battery {
	b := view.Battery{Percent: max(0, min(100, hs.Battery)), Charging: hs.Charge == ChargeCharging}
	switch {
	case b.Percent <= sec.BatteryCritical:
		b.Level = view.BatteryCritical
	case b.Percent <= sec.BatteryLow:
		b.Level = view.BatteryLow
	}
	return b
}

// micFace is the face of the mic key over f, the face with the overlays
// of the modules before this one (such as NO MIC of the audio module).
// base is the face of the key's state with no overlay. While the
// headset is the active setup and the dongle is there: with the headset
// off, it is dim with the words NO MIC; in Bluetooth mode, it is blue
// with the word BLUETOOTH and the Bluetooth rune, as the mic of the
// dongle then sends no sound; with the switch muted, it is red with the
// word HEADSET and a headset badge. Else it is f.
func (ic icons) micFace(f, base view.Face, hs State, active bool) view.Face {
	if !active || !hs.Present {
		return f
	}
	switch {
	case !hs.Connected:
		base.Tone, base.Icon, base.Sub, base.Blink = "dim", ic.micOff, "No mic", false
		return base
	case hs.Bluetooth:
		base.Tone, base.Icon, base.Sub, base.Badge, base.Blink = "bluetooth", ic.mic, "Bluetooth", view.BadgeBluetooth, false
		return base
	case hs.Mic == MicMuted:
		base.Tone, base.Icon, base.Sub, base.Badge = "alert", ic.micOff, "Headset", view.BadgeHeadset
		return base
	}
	return f
}

// refused gives the face of a press that did nothing: the failure face
// of the key (idle, with the warn border), with reason in place of
// FAILED. It keeps the key's label and icon.
func refused(f view.Face, reason string) view.Face {
	f.Warn, f.Reason = true, reason
	f.Sub, f.SubFallback, f.Badge, f.Blink, f.Hold, f.RingTone = "", "", view.BadgeNone, false, 0, ""
	return f
}

// pressOnHeadset is the face that the mic key flashes when a press
// cannot unmute the mic: the refused face, with the headset icon and
// PRESS ON HEADSET.
func (ic icons) pressOnHeadset(base view.Face) view.Face {
	f := refused(base, "Press on headset")
	f.Icon = ic.headset
	return f
}

// headsetOffHint is the face that the output key flashes when a press
// cannot switch the setup because the headset is off: the refused face,
// with the crossed-out headset and HEADSET OFF.
func (ic icons) headsetOffHint(f view.Face) view.Face {
	f = refused(f, "Headset off")
	f.Icon = ic.headsetOff
	return f
}

// bluetoothHint is the face that the output key flashes when a press
// cannot switch the setup because the headset plays its Bluetooth link:
// the refused face, with the headset, the Bluetooth rune and BLUETOOTH.
func (ic icons) bluetoothHint(f view.Face) view.Face {
	f = refused(f, "Bluetooth")
	f.Icon, f.Badge = ic.headset, view.BadgeBluetooth
	return f
}

// SampleFaces are the sample faces of the slots that the section names,
// for `tally render`, as headset-*. For the output key: each state with
// the battery at 66 %, and for the first state that is not "default"
// also charging, low, critical and Bluetooth; then Bluetooth when not
// active, the headset off, and the two hints of a refused press. For the
// mic key: the switch muted, Bluetooth mode, the headset off and PRESS
// ON HEADSET.
func (m *mod) SampleFaces(parsed any, k module.SampleKey) []module.FaceSample {
	sec, _ := parsed.(Section)
	ic := m.icons
	on := State{Present: true, Connected: true, Battery: 66, Charge: ChargeBattery, Mic: MicLive}
	with := func(f func(*State)) State {
		s := on
		f(&s)
		return s
	}
	var out []module.FaceSample
	add := func(name string, f view.Face) { out = append(out, module.FaceSample{Name: "headset-" + name, Face: f}) }
	switch k.Slot {
	case "":
	case sec.Output:
		names := slices.Clone(k.States)
		if !slices.Contains(names, "default") {
			names = append(names, "default")
		}
		output := func(name string, hs State) view.Face {
			st := state.New(name)
			return ic.outputFace(k.Face(st), k.Selected(st), k.Base, hs, sec)
		}
		active := ""
		for _, name := range names {
			line := name
			if name == "default" {
				line = ""
			} else if active == "" {
				active = name
			}
			add(name, output(line, on))
		}
		for _, s := range []struct {
			name, line string
			state      State
		}{
			{"charging", active, with(func(s *State) { s.Charge = ChargeCharging })},
			{"low", active, with(func(s *State) { s.Battery = sec.BatteryLow })},
			{"critical", active, with(func(s *State) { s.Battery = sec.BatteryCritical })},
			{"bluetooth", active, with(func(s *State) { s.Bluetooth = true })},
			{"bluetooth-idle", "", with(func(s *State) { s.Bluetooth = true })},
			{"off", active, State{Present: true, Battery: -1}},
		} {
			if s.line == "" && s.name != "bluetooth-idle" {
				continue
			}
			add(s.name, output(s.line, s.state))
		}
		base := output(active, on)
		add("hint-off", ic.headsetOffHint(base))
		add("hint-bluetooth", ic.bluetoothHint(base))
	case sec.MicKey:
		mic := func(name string, hs State) view.Face {
			f := k.Face(state.New(name))
			return ic.micFace(f, f, hs, true)
		}
		add("muted", mic("muted", with(func(s *State) { s.Mic = MicMuted })))
		add("bluetooth", mic("live", with(func(s *State) { s.Bluetooth = true })))
		add("off", mic("", State{Present: true, Battery: -1}))
		add("press", ic.pressOnHeadset(k.Face(state.New(""))))
	}
	return out
}
