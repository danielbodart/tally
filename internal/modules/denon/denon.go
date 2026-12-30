// Package denon is the Denon module: the power, the input, the volume,
// the mute and the sound mode of Denon AV receivers, over the telnet
// protocol (docs/av-control.md, "Denon AVR-X2300W"). It gives:
//
//   - the section "denon": {"receivers": {"<id>": {"host": "<address>",
//     "port": 23}}}. The port is 23 by default. The id names the
//     receiver in the sources and the actions. It is also its device
//     lane: two commands to one receiver never overlap.
//   - the sources below. Each one takes the id of a receiver as its
//     first argument. The id can be left out when the section has one
//     receiver. A receiver with no connection is the state "offline":
//     the driver connects again with backoff.
//   - "denon.power": "on", "standby" or "offline".
//   - "denon.input": the name is the code of the input, such as
//     "SAT/CBL". The field "label" is the name that the user gave to the
//     input in the receiver (SSFUN), "index" its place in
//     "denon.inputs", and "power" is "on" or "standby". The receiver
//     keeps its input in standby.
//   - "denon.live <code>": "live" when the receiver is on with this
//     input, "idle" when it is on with another input, "standby" or
//     "offline". It is the state of an input key. Fields: "code",
//     "label", "input".
//   - "denon.volume": "on", "muted", "standby" or "offline". The field
//     "level" is the percent of the maximum volume (MVMAX), for a level
//     panel. "volume" is the receiver's own number (0 to 98, in steps of
//     0.5), "db" is volume - 80, "max" the maximum, and "muted" "true"
//     or "false".
//   - "denon.inputs": the inputs in use (SSSOD), with their names
//     (SSFUN), for a list: "count", then "code.<i>" and "label.<i>" for
//     i from 0, and "index" of the selected input. The name is "ready",
//     "loading" (connected, before the reply to SSSOD) or "offline". An
//     input that SSFUN does not name, such as BT, has a fixed name, such
//     as "Bluetooth".
//   - "denon.sound-mode": the name is the sound mode, such as "STEREO";
//     the field "mode" too.
//   - the actions, with the same optional first argument:
//     "denon.power on|standby|toggle", "denon.input <code>",
//     "denon.volume +N|-N|<level>" (in the receiver's steps; a dial turn
//     gives {direction}{step}), "denon.mute on|off|toggle", and
//     "denon.raw <command>", the escape hatch: one command as the
//     protocol gives it, such as "MSSTEREO".
//
// An action takes the device lane of the receiver, then the lane of its
// telnet connection. The device lane has the id of the receiver: other
// modules that use the same id share it. The volume and the mute show
// their change at once, so a fast run of dial turns adds up. Then the
// action sends the query of what it changed (PW?, SI?, MV?, MU?, MS?).
// Each value from the receiver wins over the change, also a value that
// did not change: so a command that the receiver ignores shows its old
// value again. These actions do not wait for the reply.
//
// The power and the input show no change of their own: their state
// always comes from the receiver. The action waits until the receiver
// tells the new state. A receiver that turns on from standby ignores
// commands for a few seconds, so the action sends the command and its
// query again each ConfirmEvery, and fails after ConfirmFor.
package denon

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/jsfmt"
)

// The names of the module.
const (
	Name = "denon"

	PowerSource     = "denon.power"
	InputSource     = "denon.input"
	LiveSource      = "denon.live"
	VolumeSource    = "denon.volume"
	InputsSource    = "denon.inputs"
	SoundModeSource = "denon.sound-mode"

	PowerAction  = "denon.power"
	InputAction  = "denon.input"
	VolumeAction = "denon.volume"
	MuteAction   = "denon.mute"
	RawAction    = "denon.raw"
)

// DefaultPort is the telnet port.
const DefaultPort = 23

// maxScale is the top of the receiver's volume scale, when it gave no
// MVMAX.
const maxScale = 98

// The power of a receiver.
const (
	On      = "on"
	Standby = "standby"
)

// Status is what a receiver tells.
type Status struct {
	// Online tells that the module has the telnet connection.
	Online bool
	// Power is On, Standby, or "" when not known.
	Power string
	// Input is the code of the selected input, or "".
	Input string

	HasVolume bool
	Volume    float64
	HasMax    bool
	Max       float64
	HasMute   bool
	Muted     bool
	SoundMode string

	// Names are the names of the inputs, by code: the names from SSFUN,
	// and the fixed names of the driver for the inputs that SSFUN does
	// not name.
	Names map[string]string
	// Inputs are the inputs in use (SSSOD), with their names.
	Inputs []Input
}

// Input is one input of the list.
type Input struct{ Code, Label string }

// Label gives the name of an input: its name in the receiver, or its
// code.
func (s Status) Label(code string) string {
	if n := s.Names[code]; n != "" {
		return n
	}
	return code
}

// Conn is the connection to one receiver: the driver. It connects and
// connects again by itself.
type Conn interface {
	// States sends each change of the status. It has a value at once:
	// offline until the first connection. Values that the reader did
	// not take yet merge into the newest, so a reader that comes late
	// can get the first online value first.
	States() <-chan Status
	// Send writes one command, with no CR. Offline, it fails with
	// "denon <host> is offline".
	Send(ctx context.Context, cmd string) error
	// Close disconnects. States closes.
	Close() error
}

// Options are the drivers of the module.
type Options struct {
	// Dial connects to the receiver at host and port. log writes one
	// line to the log. nil connects to none: each receiver stays
	// offline. Net is the driver on every system.
	Dial func(host string, port int, log func(string)) Conn
}

// Config is the parsed "denon" section.
type Config struct {
	// Receivers are in the order of the file.
	Receivers []Receiver
}

// Receiver is one receiver of the section.
type Receiver struct {
	ID, Host string
	Port     int
}

// New gives the Denon module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct{ o Options }

func (*mod) Name() string { return Name }

func sources() []string {
	return []string{PowerSource, InputSource, LiveSource, VolumeSource, InputsSource, SoundModeSource}
}

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: sources(), Actions: []string{PowerAction, InputAction, VolumeAction, MuteAction, RawAction}}
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Args: args}
}

// args gives the ids of the receivers: the first argument of each
// source.
func args(parsed any) map[string][]string {
	c, _ := parsed.(Config)
	ids := []string{}
	for _, r := range c.Receivers {
		ids = append(ids, r.ID)
	}
	out := map[string][]string{}
	for _, s := range sources() {
		out[s] = ids
	}
	return out
}

var idRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// check reads the "denon" section.
func check(o *jsonx.Object, _ module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.denon"
	o = jsonx.Obj(o, path, "receivers")
	rs, ok := o.Get("receivers").(*jsonx.Object)
	if !ok || rs.Len() == 0 {
		jsonx.Fail(path+".receivers", `must be an object from an id to a receiver, such as {"playroom": {"host": "playroom-avr.lan"}}`)
	}
	c := Config{}
	for _, id := range rs.Keys() {
		p := path + ".receivers." + id
		if !idRE.MatchString(id) {
			jsonx.Fail(p, `must be letters, digits, _, . or -, such as "playroom"`)
		}
		ro := jsonx.Obj(rs.Get(id), p, "host", "port")
		host := jsonx.Str(ro.Get("host"), p+".host")
		if host == "" {
			jsonx.Fail(p+".host", "must be the address of the receiver")
		}
		port := DefaultPort
		if v := ro.Get("port"); jsonx.Defined(v) {
			port = jsonx.Whole(v, p+".port", 1, 65535, "ports")
		}
		c.Receivers = append(c.Receivers, Receiver{ID: id, Host: host, Port: port})
	}
	return c, nil
}

// Samples are sample states of the sources, for `tally render`.
func (*mod) Samples(src string) []module.Sample {
	room := Status{Online: true, Power: On, Input: "SAT/CBL", HasVolume: true, Volume: 45.5, HasMax: true, Max: 98,
		HasMute: true, SoundMode: "STEREO", Names: map[string]string{"SAT/CBL": "Sky", "GAME": "Switch"},
		Inputs: []Input{{"SAT/CBL", "Sky"}, {"GAME", "Switch"}}}
	muted := room
	muted.Muted = true
	standby := room
	standby.Power = Standby
	offline := Status{}
	var out []module.Sample
	add := func(name string, st Status, f func(Status) state.State) {
		out = append(out, module.Sample{Name: name, State: f(st)})
	}
	switch src {
	case PowerSource:
		add("on", room, powerState)
		add("standby", standby, powerState)
	case InputSource:
		add("sky", room, inputState)
	case LiveSource:
		live := func(s Status) state.State { return liveState(s, "SAT/CBL") }
		add("live", room, live)
		other := room
		other.Input = "GAME"
		add("idle", other, live)
		add("standby", standby, live)
	case VolumeSource:
		add("on", room, volumeState)
		add("muted", muted, volumeState)
	case InputsSource:
		add("ready", room, inputsState)
		loading := room
		loading.Inputs = nil
		add("loading", loading, inputsState)
	case SoundModeSource:
		add("stereo", room, soundModeState)
	default:
		return nil
	}
	add("offline", offline, powerState)
	return out
}

func (m *mod) Mount(h module.Host, parsed any) func() {
	c, _ := parsed.(Config)
	mt := &mounted{h: h, byID: map[string]*receiver{}}
	for _, r := range c.Receivers {
		rc := &receiver{mt: mt, Receiver: r, lane: core.NewLane(), subs: map[int]*sub{}}
		mt.list = append(mt.list, rc)
		mt.byID[r.ID] = rc
		if m.o.Dial != nil {
			rc.conn = m.o.Dial(r.Host, r.Port, h.Log)
			states := rc.conn.States()
			// The reader is the module's own goroutine: it does not count
			// as work, only its posts do.
			go func() {
				for st := range states {
					h.Post(func() { rc.set(st) })
				}
			}()
		}
	}
	for _, s := range []struct {
		name string
		n    int // the arguments after the id
		f    func(Status, []string) state.State
	}{
		{PowerSource, 0, func(s Status, _ []string) state.State { return powerState(s) }},
		{InputSource, 0, func(s Status, _ []string) state.State { return inputState(s) }},
		{LiveSource, 1, func(s Status, a []string) state.State { return liveState(s, a[0]) }},
		{VolumeSource, 0, func(s Status, _ []string) state.State { return volumeState(s) }},
		{InputsSource, 0, func(s Status, _ []string) state.State { return inputsState(s) }},
		{SoundModeSource, 0, func(s Status, _ []string) state.State { return soundModeState(s) }},
	} {
		h.Source(s.name, source{mt: mt, name: s.name, n: s.n, f: s.f})
	}
	h.Action(PowerAction, action{mt: mt, plan: planPower, confirm: PowerSource, of: powerState})
	h.Action(InputAction, action{mt: mt, plan: planInput, confirm: InputSource, of: inputState})
	h.Action(VolumeAction, action{mt: mt, plan: planVolume, volume: true})
	h.Action(MuteAction, action{mt: mt, plan: planMute})
	h.Action(RawAction, action{mt: mt, plan: planRaw})
	return func() {
		for _, rc := range mt.list {
			if rc.conn != nil {
				_ = rc.conn.Close()
			}
		}
	}
}

// mounted is the module on one host.
type mounted struct {
	h    module.Host
	list []*receiver
	byID map[string]*receiver
}

// lookup gives the receiver of the arguments, and the arguments after
// its id. The id comes first; it can be left out when the section has
// one receiver.
func (mt *mounted) lookup(args []string, n int) (*receiver, []string, error) {
	switch {
	case len(args) == n+1:
		if rc := mt.byID[args[0]]; rc != nil {
			return rc, args[1:], nil
		}
		return nil, nil, errors.New("no receiver " + strconv.Quote(args[0]) + " in the \"denon\" section")
	case len(args) == n && len(mt.list) == 1:
		return mt.list[0], args, nil
	case len(args) == n && len(mt.list) == 0:
		return nil, nil, errors.New("no receiver in the \"denon\" section")
	case len(args) == n:
		return nil, nil, errors.New("more than one receiver: give the id of one first")
	}
	want := "the id of a receiver (it can be left out when there is one)"
	if n > 0 {
		want += " and " + strconv.Itoa(n) + " more"
	}
	return nil, nil, errors.New("takes " + want + ": got " + strconv.Itoa(len(args)) + " arguments")
}

// receiver is one receiver. It is the loop's.
type receiver struct {
	Receiver
	mt   *mounted
	conn Conn
	// lane is the transport lane: one command at a time on the telnet
	// connection.
	lane *core.Lane
	st   Status
	subs map[int]*sub
	next int
}

// sub is one open source of the receiver.
type sub struct {
	f    func(Status) state.State
	emit func(state.State)
	last state.State
}

// set takes a new status, and emits each source whose state changed.
func (rc *receiver) set(st Status) {
	rc.st = st
	for id := 0; id < rc.next; id++ {
		if s := rc.subs[id]; s != nil {
			if now := s.f(st); !now.Equal(s.last) {
				s.last = now
				s.emit(now)
			}
		}
	}
}

func powerState(s Status) state.State {
	switch {
	case !s.Online || s.Power == "":
		return state.New("offline")
	}
	return state.New(s.Power)
}

func inputState(s Status) state.State {
	if !s.Online || s.Power == "" {
		return state.New("offline")
	}
	kv := []string{"code", s.Input, "label", s.Label(s.Input), "power", s.Power}
	if i := s.index(s.Input); i >= 0 {
		kv = append(kv, "index", strconv.Itoa(i))
	}
	return state.New(s.Input, kv...)
}

// index gives the place of an input in the list, or -1.
func (s Status) index(code string) int {
	for i, in := range s.Inputs {
		if in.Code == code {
			return i
		}
	}
	return -1
}

func liveState(s Status, code string) state.State {
	kv := []string{"code", code, "label", s.Label(code), "input", s.Input}
	switch {
	case !s.Online || s.Power == "":
		return state.New("offline", "code", code)
	case s.Power == Standby:
		return state.New("standby", kv...)
	case s.Input == code:
		return state.New("live", kv...)
	}
	return state.New("idle", kv...)
}

func volumeState(s Status) state.State {
	if !s.Online || s.Power == "" {
		return state.New("offline")
	}
	name := s.Power
	if s.Power == On && s.Muted {
		name = "muted"
	}
	kv := []string{"muted", strconv.FormatBool(s.Muted)}
	if s.HasVolume {
		top := s.top()
		pct := min(100, max(0, s.Volume/top*100))
		kv = append(kv, "level", num(pct, 1), "volume", num(s.Volume, 1), "db", num(s.Volume-80, 1), "max", num(top, 1))
	}
	return state.New(name, kv...)
}

// top gives the highest volume: MVMAX, or the top of the scale.
func (s Status) top() float64 {
	if s.HasMax && s.Max > 0 {
		return s.Max
	}
	return maxScale
}

func inputsState(s Status) state.State {
	if !s.Online {
		return state.New("offline")
	}
	if len(s.Inputs) == 0 {
		// Connected, and SSSOD did not reply yet.
		return state.New("loading", "count", "0", "input", s.Input)
	}
	kv := []string{"count", strconv.Itoa(len(s.Inputs)), "input", s.Input}
	for i, in := range s.Inputs {
		n := strconv.Itoa(i)
		kv = append(kv, "code."+n, in.Code, "label."+n, in.Label)
	}
	if i := s.index(s.Input); i >= 0 {
		kv = append(kv, "index", strconv.Itoa(i))
	}
	return state.New("ready", kv...)
}

func soundModeState(s Status) state.State {
	if !s.Online {
		return state.New("offline")
	}
	return state.New(s.SoundMode, "mode", s.SoundMode)
}

// num writes a number with at most d decimals, as JavaScript does.
func num(v float64, d int) string {
	p := 1.0
	for range d {
		p *= 10
	}
	return jsfmt.String(jsfmt.Round(v*p) / p)
}

// source is one of the sources of the module. n is the number of its
// arguments after the id of the receiver.
type source struct {
	mt   *mounted
	name string
	n    int
	f    func(Status, []string) state.State
}

func (src source) Open(env core.Env, emit func(state.State)) core.Handle {
	rc, rest, err := src.mt.lookup(env.Args, src.n)
	if err != nil {
		env.Log(core.SourceRef{Name: src.name, Args: env.Args}.String() + ": " + err.Error())
		emit(state.New("offline"))
		return handle{}
	}
	s := &sub{f: func(st Status) state.State { return src.f(st, rest) }, emit: emit}
	id := rc.next
	rc.next++
	rc.subs[id] = s
	s.last = s.f(rc.st)
	emit(s.last)
	return handle{close: func() { delete(rc.subs, id) }}
}

// handle is an open source. The receiver pushes its changes by itself:
// a refresh does nothing.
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

// plan gives the command of an action for the status now, and the
// change that the command makes. It runs on the loop. The change
// applies later, to the status of that time: see action.
type plan func(st Status, arg string) (cmd string, change func(*Status), err error)

// action is one of the actions of the module. Each takes one argument
// after the id of the receiver. volume tells that its result has the
// new state of the volume, for the dial that turned. An action with
// confirm shows no change: it waits until the receiver itself tells
// the new state of the source confirm (the state that of gives), and
// sends again until then (see Do).
type action struct {
	mt      *mounted
	plan    plan
	volume  bool
	confirm string
	of      func(Status) state.State
}

// The times of a confirmed action. A receiver that turns on from
// standby ignores the commands for a few seconds: in the first trial,
// SIBD right after PWON did nothing.
const (
	// ConfirmEvery is the time between two sends of the command.
	ConfirmEvery = time.Second
	// ConfirmFor is the longest time that an action waits for the
	// receiver to confirm.
	ConfirmFor = 10 * time.Second
)

// Do takes the lanes, plans the command on the status now, and sends
// it. Then it shows the change at once: it applies the change to the
// status of that time, not to a copy from before the send, so a push
// that came during the wait for the gap stays. Offline, it shows
// nothing. Last, it sends the query of the command (see query), so
// that the receiver's own value corrects or confirms the change, also
// when the receiver ignores the command and sends no reply.
//
// The power and the input show no change: the state always comes from
// the receiver. The action waits until the receiver tells the new
// state. It sends the command and the query again each ConfirmEvery,
// and fails after ConfirmFor. It holds the device lane while it waits,
// so the next command to the receiver goes after it.
func (a action) Do(ctx context.Context, x core.Exec, args []string) core.Result {
	r := core.Result{}
	fail := func(err string) core.Result {
		r.Code, r.Stderr = 1, err
		return r
	}
	rc, rest, err := a.mt.lookup(args, 1)
	if err != nil {
		return fail(err.Error())
	}
	if _, _, err := a.plan(Status{Online: true, Power: On, HasVolume: true}, rest[0]); err != nil {
		return fail(err.Error())
	}
	offline := "denon " + rc.Host + " is offline"
	if rc.conn == nil {
		return fail(offline)
	}
	h := a.mt.h
	release, err := core.AcquireBoth(ctx, h.DeviceLane(rc.ID), rc.lane)
	if err != nil {
		return fail(err.Error())
	}
	defer release()
	var cmd string
	var change func(*Status)
	var perr error
	var online bool
	var want string
	if !onLoop(ctx, h, func(done func()) {
		online = rc.st.Online
		cmd, change, perr = a.plan(rc.st, rest[0])
		if perr == nil && a.of != nil && change != nil {
			st := rc.st.clone()
			change(&st)
			want = a.of(st).Name
		}
		done()
	}) {
		return fail(ctx.Err().Error())
	}
	switch {
	case !online:
		return fail(offline)
	case perr != nil:
		return fail(perr.Error())
	}
	if err := rc.conn.Send(ctx, cmd); err != nil {
		return fail(err.Error())
	}
	if want != "" && x != nil {
		core.Sent(ctx)
		if err := a.await(ctx, x, rc, cmd, want); err != nil {
			return fail(err.Error())
		}
		return r
	}
	var vol state.State
	onLoop(ctx, h, func(done func()) {
		if rc.st.Online && change != nil {
			st := rc.st.clone()
			change(&st)
			rc.set(st)
		}
		vol = volumeState(rc.st)
		done()
	})
	if q := query(cmd); q != "" {
		// The command went out: a failed query does not fail it. A
		// lost connection shows as offline by itself.
		_ = rc.conn.Send(ctx, q)
	}
	if a.volume {
		r.State = &vol
	}
	// The query corrects the state that shows, but the action does not
	// wait for it.
	r.Unchecked = true
	return r
}

// await waits until the source of a.confirm shows want, as the
// receiver tells it. The command went out once. Each ConfirmEvery with
// no confirmation, it sends the command again; each send has its query.
func (a action) await(ctx context.Context, x core.Exec, rc *receiver, cmd, want string) error {
	wait := core.ActionRef{Name: core.WaitFor, Wait: core.Wait{
		Source: core.SourceRef{Name: a.confirm, Args: []string{rc.ID}}, State: want, Timeout: ConfirmEvery}}
	for sent := ConfirmEvery; ; sent += ConfirmEvery {
		if q := query(cmd); q != "" {
			if err := rc.conn.Send(ctx, q); err != nil {
				return err
			}
		}
		r := x.Run(ctx, wait, nil)
		switch {
		case !r.Failed():
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case sent >= ConfirmFor:
			return errors.New("the receiver did not take " + cmd + " in " + ConfirmFor.String())
		}
		if err := rc.conn.Send(ctx, cmd); err != nil {
			return err
		}
	}
}

// query gives the query that reads what a command changed: "MV?" for
// "MV455". It gives "" for a query, and for a command whose value the
// module does not show.
func query(cmd string) string {
	if strings.HasSuffix(cmd, "?") || len(cmd) < 3 {
		return ""
	}
	switch p := cmd[:2]; p {
	case "PW", "SI", "MV", "MU", "MS", "ZM":
		return p + "?"
	}
	return ""
}

// clone gives a copy of the status that shares no map or slice.
func (s Status) clone() Status {
	names := make(map[string]string, len(s.Names))
	for k, v := range s.Names {
		names[k] = v
	}
	s.Names = names
	s.Inputs = append([]Input(nil), s.Inputs...)
	return s
}

func planPower(st Status, arg string) (string, func(*Status), error) {
	on := false
	switch arg {
	case "on":
		on = true
	case "standby":
	case "toggle":
		on = st.Power != On
	default:
		return "", nil, errors.New(`takes "on", "standby" or "toggle", not ` + strconv.Quote(arg))
	}
	if on {
		return "PWON", func(s *Status) { s.Power = On }, nil
	}
	return "PWSTANDBY", func(s *Status) { s.Power = Standby }, nil
}

func planInput(_ Status, arg string) (string, func(*Status), error) {
	if !command(arg) || strings.ContainsAny(arg, " ") {
		return "", nil, errors.New("takes the code of an input, such as \"SAT/CBL\", not " + strconv.Quote(arg))
	}
	return "SI" + arg, func(s *Status) { s.Input = arg }, nil
}

func planMute(st Status, arg string) (string, func(*Status), error) {
	var muted bool
	switch arg {
	case "on":
		muted = true
	case "off":
	case "toggle":
		muted = !st.Muted
	default:
		return "", nil, errors.New(`takes "on", "off" or "toggle", not ` + strconv.Quote(arg))
	}
	change := func(s *Status) { s.HasMute, s.Muted = true, muted }
	if muted {
		return "MUON", change, nil
	}
	return "MUOFF", change, nil
}

// planVolume reads "+N" and "-N" as a change of the volume now, and a
// number as the new volume, in the receiver's steps. The volume stays
// in 0 to the maximum, in steps of 0.5.
func planVolume(st Status, arg string) (string, func(*Status), error) {
	v, err := strconv.ParseFloat(arg, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return "", nil, errors.New(`takes +N, -N or a level such as "45.5", not ` + strconv.Quote(arg))
	}
	target := v
	if strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, "-") {
		if !st.HasVolume {
			return "", nil, errors.New("the volume is not known yet")
		}
		target = st.Volume + v
	}
	top := math.Floor(st.top()*2) / 2
	target = max(0, min(top, math.Round(target*2)/2))
	return "MV" + level(target), func(s *Status) { s.HasVolume, s.Volume = true, target }, nil
}

// level writes a volume as the receiver reads it: 45 is "45", 45.5 is
// "455", 5 is "05".
func level(v float64) string {
	halves := int(math.Round(v * 2))
	s := strconv.Itoa(halves / 2)
	if len(s) < 2 {
		s = "0" + s
	}
	if halves%2 == 1 {
		s += "5"
	}
	return s
}

func planRaw(_ Status, arg string) (string, func(*Status), error) {
	if !command(arg) {
		return "", nil, errors.New("takes one command of the protocol, such as \"MSSTEREO\", not " + strconv.Quote(arg))
	}
	return arg, nil, nil
}

// command tells if s can be one command: not empty, printable, with no
// CR or LF.
func command(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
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
