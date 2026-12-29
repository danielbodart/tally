// Package camera is the camera module: a camera behind a smart plug and
// the fade to black of its ATEM switcher, on one generic key. It gives:
//
//   - the section "camera": from the id of a key to its camera:
//     {"<id>": {"atem": "<switcher>", "device": "<V4L2 name>", "power":
//     {"on": [command], "off": [command], "status": [command], "every":
//     "30s"}}}. The power commands run with the action "exec" of the
//     command module; the fade is the action "atem.fade" of the ATEM
//     module. The module links to them by name only.
//   - the source "camera", with the id as its argument. See camera.state.
//   - the action "camera.toggle", with the id: the tap of the key.
//   - the action "camera.power", with the id and "on" or "off".
//   - the overlay of the key: the ring of a fade, the words of a hold, the
//     name of the program that uses the camera, and the failure face of
//     a fade.
package camera

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The names of the module, and the names that it uses.
const (
	Name   = "camera"
	Source = "camera"
	Toggle = "camera.toggle"
	Power  = "camera.power"
	// atemSource and atemFade are the names of the ATEM module.
	atemSource = "atem"
	atemFade   = "atem.fade"
)

// powerPolls are the times after a power command at which the power
// status runs again.
var powerPolls = []time.Duration{3 * time.Second, 10 * time.Second}

// defaultEvery is the time between two runs of the power status.
const defaultEvery = 30 * time.Second

// Use tells if a program uses a camera.
type Use struct {
	// On tells that a program uses the camera.
	On bool
	// App is the name of the program, or "" when it has none.
	App string
}

// Uses follows the programs that use a camera: the driver.
type Uses interface {
	// Changes sends the use of the camera whose V4L2 name holds device,
	// at each change, and first the use at the start. While the camera
	// is not there, the use is the zero Use. Values that the reader did
	// not take yet merge into the newest. The channel closes when ctx
	// ends.
	Changes(ctx context.Context, device string) <-chan Use
}

// Options are the drivers of the module.
type Options struct {
	// Uses follows the programs that use a camera. nil: no program uses
	// one. On Linux, see Linux.
	Uses Uses
}

// Entry is the camera of one key in the section.
type Entry struct {
	// Slot is the id of the key.
	Slot string
	// Atem is the name of the switcher in the "atem" section.
	Atem string
	// Device is a part of the V4L2 name of the camera, or "" for no
	// check of its use.
	Device string
	// On, Off and Status are the power commands. Status prints "on" or
	// "off" on its first line; other output, or a failure, is not known.
	On, Off, Status []string
	// Every is the time between two runs of Status.
	Every time.Duration
}

// Config is the parsed "camera" section.
type Config struct {
	Entries []Entry
}

// Uses gives the names of the other modules that the cameras use.
func (Config) Uses() []string {
	return []string{core.ExecAction, atemSource, atemFade}
}

// New gives the camera module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct{ o Options }

func (*mod) Name() string { return Name }

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: []string{Source}, Actions: []string{Toggle, Power}}
}

// Moved are the forms of the old camera key, and where they went.
var Moved = map[string]string{
	"kind.camera": `a key with an "id" and the "camera" section: {"camera": {"<id>": {"atem": ..., "power": ...}}}, ` +
		`and on the key "status": {"source": "camera", "args": ["<id>"]}, "press": {"action": "camera.toggle", "args": ["<id>"]} ` +
		`and "longPress": {"action": "camera.power", "args": ["<id>", "off"]}; see the README`,
	"key.power":  `the "power" of the key's entry in the "camera" section`,
	"key.device": `the "device" of the key's entry in the "camera" section`,
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Moved: Moved, Link: link}
}

// check reads the "camera" section.
func check(o *jsonx.Object, env module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.camera"
	if o.Len() == 0 {
		jsonx.Fail(path, `must be an object from the id of a key to its camera, such as {"camera": {"atem": "studio", "power": {...}}}`)
	}
	var c Config
	for _, id := range o.Keys() {
		p := path + "." + id
		if env.HasKey != nil && !env.HasKey(id) {
			jsonx.Fail(p, `"`+id+`" is not the id of a key`)
		}
		if env.KeyStatus != nil {
			want := core.SourceRef{Name: Source, Args: []string{id}}
			if ref, _ := env.KeyStatus(id); ref.Key() != want.Key() {
				jsonx.Fail(p, `the key "`+id+`" needs "status": {"source": "camera", "args": ["`+id+`"]}`)
			}
		}
		eo := jsonx.Obj(o.Get(id), p, "atem", "device", "power")
		e := Entry{Slot: id, Atem: jsonx.Str(eo.Get("atem"), p+".atem"), Every: defaultEvery}
		if e.Atem == "" {
			jsonx.Fail(p+".atem", `must be the name of a switcher in the "atem" section`)
		}
		if env.HasSource != nil && !env.HasSource(atemSource) {
			jsonx.Fail(p+".atem", "needs the atem module, and this tally has none")
		}
		if d := jsonx.OptStr(eo.Get("device"), p+".device"); d != nil {
			if *d == "" {
				jsonx.Fail(p+".device", "must be a part of the camera's V4L2 name, such as \"ATEM Mini Pro\"")
			}
			e.Device = *d
		}
		pv := eo.Get("power")
		if !jsonx.Defined(pv) {
			jsonx.Fail(p+".power", `is needed: {"on": [command...], "off": [command...], "status": [command...]}`)
		}
		po := jsonx.Obj(pv, p+".power", "on", "off", "status", "every")
		e.On = jsonx.Argv(po.Get("on"), p+".power.on")
		e.Off = jsonx.Argv(po.Get("off"), p+".power.off")
		e.Status = jsonx.Argv(po.Get("status"), p+".power.status")
		if ev := po.Get("every"); jsonx.Defined(ev) {
			s := jsonx.Str(ev, p+".power.every")
			d, err := time.ParseDuration(s)
			if err != nil || d <= 0 {
				jsonx.Fail(p+".power.every", `must be a time such as "30s"`)
			}
			e.Every = d
		}
		if env.HasAction != nil && !env.HasAction(core.ExecAction) {
			jsonx.Fail(p+".power", "needs the command module, and this tally has none")
		}
		c.Entries = append(c.Entries, e)
	}
	return c, nil
}

// link checks that each camera names a switcher of the "atem" section.
func link(parsed any, env module.CheckEnv) (err error) {
	defer jsonx.Catch(&err)
	c, _ := parsed.(Config)
	for _, e := range c.Entries {
		names, ok := env.SourceArgs(atemSource)
		if ok && !slices.Contains(names, e.Atem) {
			jsonx.Fail("config.camera."+e.Slot+".atem", `"`+e.Atem+`" is not a switcher in the "atem" section`)
		}
	}
	return nil
}

// SampleFaces are the sample faces of a camera key, for `tally render`:
// each state, a program that uses the camera, the failure, the hold on
// READY and FTB, the waiting ring of STARTING, and the fade to each
// target. The module gives the key's status, so these are all the
// samples of the key.
func (*mod) SampleFaces(parsed any, k module.SampleKey) []module.FaceSample {
	slot, face := k.Slot, k.Face
	c, _ := parsed.(Config)
	if !slices.ContainsFunc(c.Entries, func(e Entry) bool { return e.Slot == slot }) {
		return nil
	}
	at := func(name string, kv ...string) state.State {
		base := name
		if name == "fading" {
			base = "ready"
		}
		return state.New(name, append([]string{"base", base}, kv...)...)
	}
	var out []module.FaceSample
	add := func(name string, s state.State, hold float64) {
		f := overlay(face(s), module.Ctx{Slot: slot, State: s, Hold: hold, Face: face})
		out = append(out, module.FaceSample{Name: name, Face: f})
	}
	for _, name := range []string{"off", "unknown", "starting", "ready", "live", "ftb"} {
		add(name, at(name), 0)
	}
	add("live-app", at("live", "use", "on", "app", "Zoom"), 0)
	add("failed", state.New("", "failed", "true"), 0)
	for _, name := range []string{"ready", "ftb"} {
		for _, p := range []float64{0.3, 0.7, 1} {
			add(name+"-hold-"+strconv.Itoa(int(p*100)), at(name), p)
		}
	}
	// The waiting ring of STARTING is the engine's: here at two points
	// of its lap.
	for _, p := range []float64{0.3, 0.7} {
		add("starting-wait-"+strconv.Itoa(int(p*100)), at("starting"), 0)
		out[len(out)-1].Face.Hold = p
	}
	for _, target := range []string{"ftb", "ready", "live"} {
		for _, p := range []float64{0, 0.3, 0.7, 1} {
			add("fading-"+target+"-"+strconv.Itoa(int(p*100)),
				at("fading", "target", target, "progress", strconv.FormatFloat(p, 'g', -1, 64)), 0)
		}
	}
	return out
}

func (m *mod) Mount(h module.Host, parsed any) func() {
	c, _ := parsed.(Config)
	mt := &mounted{h: h, uses: m.o.Uses, byslot: map[string]*cam{}}
	for _, e := range c.Entries {
		c := &cam{mt: mt, e: e, power: powerUnknown, atem: state.New("offline"), emits: map[int]func(state.State){}}
		c.last = c.state()
		mt.byslot[e.Slot] = c
		h.Overlay(e.Slot, module.Overlay{Key: overlay})
	}
	h.Source(Source, source{mt})
	h.Action(Toggle, toggleAction{mt})
	h.Action(Power, powerAction{mt})
	return func() {
		for _, c := range mt.byslot {
			c.close()
		}
	}
}

// mounted is the module on one host.
type mounted struct {
	h      module.Host
	uses   Uses
	byslot map[string]*cam
}

func (mt *mounted) lookup(args []string) (*cam, string) {
	if len(args) == 0 {
		return nil, "needs the id of a camera key"
	}
	c := mt.byslot[args[0]]
	if c == nil {
		return nil, "no camera " + strconv.Quote(args[0]) + " in the \"camera\" section"
	}
	return c, ""
}

// The power of a camera, as its status tells it.
const (
	powerUnknown = "unknown"
	powerOn      = "on"
	powerOff     = "off"
)

// powerOf reads the result of the power status: the name "on" or "off",
// in any case. A failure is not known.
func powerOf(r core.Result) string {
	if r.Code != 0 || r.State == nil {
		return powerUnknown
	}
	switch strings.ToLower(r.State.Name) {
	case "on":
		return powerOn
	case "off":
		return powerOff
	}
	return powerUnknown
}

// cam is one camera. It is the loop's.
type cam struct {
	mt    *mounted
	e     Entry
	power string
	// atem is the state of the switcher, from its source.
	atem state.State
	use  Use
	// open tells that the source is open: the power status, the watch
	// of the switcher and the use of the camera run.
	open   bool
	emits  map[int]func(state.State)
	next   int
	report func(core.Result)
	serial *core.Serial
	cancel context.CancelFunc
	stops  []func()
	ticker *clock.Ticker
	// polls are the runs of the power status after a power command.
	polls   []clock.Timer
	pollGen int
	// pending tells that the fade of a tap runs, until its result. A
	// change away from the fade waits for it (deferred), so the key
	// draws the new state and the failure once.
	pending, deferred bool
	// failed shows the failure face after a failed fade, until failTimer.
	failed    bool
	failTimer clock.Timer
	failGen   int
	// last is the state of the last emit, or at the start the state of
	// no input yet: an input that changes nothing does not emit. emitted
	// tells that an emit was.
	last    state.State
	emitted bool
}

// base gives the state of the camera without the fade that shows:
//   - "off": the power status says off. This wins over the ATEM, which
//     tells that it is gone only some seconds after the power.
//   - "ftb": the switcher's program is black, or it fades.
//   - "live": the program is on air, and a program uses the camera.
//   - "ready": the program is on air, and no program uses the camera.
//   - "starting": the power is on and the switcher is not connected yet.
//   - "unknown": the power is not known and the switcher is not
//     connected.
func (c *cam) base() string {
	sw, _ := c.atem.Get("switcher")
	if sw == "" {
		sw = c.atem.Name
	}
	switch {
	case c.power == powerOff:
		return "off"
	case sw == "black" || sw == "transition":
		return "ftb"
	case sw == "live" && c.use.On:
		return "live"
	case sw == "live":
		return "ready"
	case c.power == powerOn:
		return "starting"
	}
	return "unknown"
}

// fading tells that the switcher shows a fade.
func (c *cam) fading() bool { return c.atem.Name == "fading" }

// state gives the state of the source. Its name is the base state, or
// "fading" while a fade shows. The fields:
//
//	base      the base state
//	power     on, off or unknown
//	atem      the state of the switcher's source
//	use       on while a program uses the camera
//	app       the name of the program that uses the camera, if any
//	target    while fading: the state at the end of the fade (ftb, live or ready)
//	progress  while fading: the ring of the fade, 0 to 1
//	failed    true while the failure of a fade shows
//
// Busy is set while STARTING: the key shows the waiting ring. Quick is
// set while the power is off or not known: a tap turns it on at once,
// with no gestures.
func (c *cam) state() state.State {
	base := c.base()
	name := base
	kv := []string{"base", base, "power", c.power, "atem", c.atem.Name}
	if c.use.On {
		kv = append(kv, "use", "on")
		if c.use.App != "" {
			kv = append(kv, "app", c.use.App)
		}
	}
	if c.fading() {
		name = "fading"
		target := "ready"
		switch {
		case c.atem.Values["to"] == "black":
			target = "ftb"
		case c.use.On:
			target = "live"
		}
		kv = append(kv, "target", target, "progress", c.atem.Values["progress"])
	}
	if c.failed {
		kv = append(kv, "failed", "true")
	}
	s := state.New(name, kv...)
	s.Busy = base == "starting"
	s.Quick = base == "off" || base == "unknown"
	return s
}

// emit emits the state when it changed, or always with force (the ticks
// of a fade).
func (c *cam) emit(force bool) {
	s := c.state()
	if !force && s.Equal(c.last) {
		return
	}
	c.last, c.emitted = s, true
	for id := 0; id < c.next; id++ {
		if e := c.emits[id]; e != nil {
			e(s)
		}
	}
}

// start starts to follow the camera, at the open of its source: the
// power status now and every Every, the switcher, and the use.
func (c *cam) start() {
	if c.open {
		return
	}
	c.open = true
	h := c.mt.h
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.serial = core.NewSerial(func(done func()) {
		h.Do(core.ExecRef(c.e.Status), func(r core.Result) {
			if c.report != nil {
				c.report(core.Result{Name: r.Name, Code: r.Code, Stderr: r.Stderr})
			}
			if p := powerOf(r); p != c.power {
				c.power = p
				c.emit(false)
			}
			h.Post(done)
		})
	})
	c.serial.Run(nil)
	c.ticker = clock.Every(h.Clock(), c.e.Every, func() { h.Post(func() { c.serial.Run(nil) }) })
	c.stops = append(c.stops, h.Watch(core.SourceRef{Name: atemSource, Args: []string{c.e.Atem}}, c.atemState))
	if c.e.Device != "" && c.mt.uses != nil {
		ch := c.mt.uses.Changes(ctx, c.e.Device)
		// The reader is the module's own goroutine: it does not count as
		// work, only its posts do.
		go func() {
			for u := range ch {
				h.Post(func() { c.used(u) })
			}
		}()
	}
}

// atemState takes a new state of the switcher. A connect tells that the
// power is on; a disconnect runs the power status, as the power may be
// off. While a fade shows, each state emits: the ticks of the fade.
func (c *cam) atemState(s state.State) {
	was := c.atem
	c.atem = s
	switch {
	case was.Name == "offline" && s.Name != "offline":
		c.power = powerOn
	case s.Name == "offline" && was.Name != "offline":
		c.serial.Run(nil)
	}
	if c.pending && was.Name == "fading" && s.Name != "fading" {
		c.deferred = true
		return
	}
	c.emit(s.Name == "fading")
}

// used takes the use of the camera.
func (c *cam) used(u Use) {
	if u == c.use {
		return
	}
	c.use = u
	c.emit(false)
}

// fadeDone takes the result of the fade of a tap. A failure logs, and
// shows the failure face for module.FailFor.
func (c *cam) fadeDone(r core.Result) {
	c.pending = false
	changed := c.deferred
	c.deferred = false
	if r.Failed() {
		msg := jsfmt.Trim(r.Stderr)
		c.mt.h.Log(c.e.Slot + ": " + msg[strings.LastIndexByte(msg, '\n')+1:])
		c.fail()
		changed = true
	}
	if changed {
		c.emit(false)
	}
}

// fail shows the failure face, and ends it after module.FailFor. The
// caller emits.
func (c *cam) fail() {
	c.failed = true
	if c.failTimer != nil {
		c.failTimer.Stop()
	}
	c.failGen++
	g := c.failGen
	c.failTimer = c.mt.h.After(module.FailFor, func() {
		if g != c.failGen {
			return
		}
		c.failed, c.failTimer = false, nil
		c.emit(false)
	})
}

// poll runs the power status now, and again after each of powerPolls.
func (c *cam) poll() {
	c.stopPolls()
	c.serial.Run(nil)
	g := c.pollGen
	for _, d := range powerPolls {
		c.polls = append(c.polls, c.mt.h.After(d, func() {
			if g == c.pollGen {
				c.serial.Run(nil)
			}
		}))
	}
}

func (c *cam) stopPolls() {
	c.pollGen++
	for _, t := range c.polls {
		t.Stop()
	}
	c.polls = nil
}

func (c *cam) close() {
	c.stopPolls()
	c.failGen++
	if c.failTimer != nil {
		c.failTimer.Stop()
	}
	if c.ticker != nil {
		c.ticker.Stop()
	}
	if c.cancel != nil {
		c.cancel()
	}
	for _, s := range c.stops {
		s()
	}
}

// source is the "camera" source. Its argument is the id of the key.
type source struct{ mt *mounted }

func (src source) Open(env core.Env, emit func(state.State)) core.Handle {
	c, err := src.mt.lookup(env.Args)
	if c == nil {
		env.Log(core.SourceRef{Name: Source, Args: env.Args}.String() + ": " + err)
		return handle{}
	}
	id := c.next
	c.next++
	c.emits[id] = emit
	if c.report == nil {
		c.report = env.Report
	}
	// The state now, at once: before any input it is "unknown", which
	// is Quick, so a tap turns the power on.
	emit(c.last)
	c.start()
	return handle{close: func() { delete(c.emits, id) }}
}

// handle is an open "camera" source. The power status runs on its own
// time and after a power command, and the switcher and the use tell of
// their changes: a refresh does nothing. So a tap that fades runs no
// power status.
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

// What a tap does, by the base state.
type tap int

const (
	tapPowerOn tap = iota
	tapStarting
	tapFading
	tapFade
)

// toggleAction is "camera.toggle": the tap of the key. With the power
// off or not known, it turns the power on. While the switcher starts,
// and while a fade shows, it does nothing. Else it fades to black, or
// back from black, with "atem.fade": the fade runs on, and its failure
// shows on the key, after the action ended.
type toggleAction struct{ mt *mounted }

func (a toggleAction) Do(ctx context.Context, x core.Exec, args []string) core.Result {
	c, err := a.mt.lookup(args)
	if c == nil {
		return core.Result{Code: 1, Stderr: err}
	}
	h := a.mt.h
	var t tap
	var host string
	if !onLoop(ctx, h, func() {
		host = c.atem.Values["host"]
		switch base := c.base(); {
		case base == "off" || base == "unknown":
			t = tapPowerOn
		case base == "starting":
			t = tapStarting
		case c.fading():
			t = tapFading
		default:
			t = tapFade
			c.pending = true
			h.Do(core.ActionRef{Name: atemFade, Args: []string{c.e.Atem}}, c.fadeDone)
		}
	}) {
		return core.Result{Code: 1, Stderr: ctx.Err().Error()}
	}
	switch t {
	case tapPowerOn:
		return c.setPower(ctx, x, true)
	case tapStarting:
		h.Log(c.e.Slot + ": the ATEM " + host + " starts; the tap does nothing")
	case tapFading:
		h.Log(c.e.Slot + ": a fade runs; the tap does nothing")
	}
	return core.Result{}
}

// powerAction is "camera.power": it turns the power on or off.
type powerAction struct{ mt *mounted }

func (a powerAction) Do(ctx context.Context, x core.Exec, args []string) core.Result {
	c, err := a.mt.lookup(args)
	if c == nil {
		return core.Result{Code: 1, Stderr: err}
	}
	if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
		return core.Result{Code: 1, Stderr: `needs "on" or "off" after the id`}
	}
	return c.setPower(ctx, x, args[1] == "on")
}

// setPower runs a power command. After a success, the key shows the new
// power at once. Then the power status runs now and soon after, to
// confirm it.
func (c *cam) setPower(ctx context.Context, x core.Exec, on bool) core.Result {
	argv, word, p := c.e.Off, "off", powerOff
	if on {
		argv, word, p = c.e.On, "on", powerOn
	}
	h := c.mt.h
	h.Log(c.e.Slot + ": camera power " + word + ": " + core.Show(argv))
	r := x.Run(ctx, core.ExecRef(argv), nil)
	onLoop(ctx, h, func() {
		if r.Code == 0 && c.power != p {
			c.power = p
			c.emit(false)
		}
		if c.serial != nil {
			c.poll()
		}
	})
	r.State = nil
	return r
}

// onLoop runs f on the loop and waits for it. It is false when ctx ends
// first: the engine stopped.
func onLoop(ctx context.Context, h module.Host, f func()) bool {
	ch := make(chan struct{})
	h.Post(func() {
		f()
		close(ch)
	})
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}

// The words of a hold, by its progress: HOLD in the first half of the
// ring, OFF? in the second half, OFF when the long press acted.
const (
	holdWord, holdSure, holdDone = "Hold", "Off?", "Off"
)

// minRing is the ring at the start of a fade: only the faint track, so
// the face shows a ring at once.
const minRing = 0.0001

// overlay is the face of a camera key over its generic face:
//   - a hold: the face of the base state, with the ring, the power mark
//     and the words HOLD, OFF? and OFF. At the end, the crossed-out
//     camera.
//   - a fade: the face of "fading", with the icon of the target state
//     when "fading" has none of its own, and a ring to the progress in
//     the tone of the target state.
//   - "starting": the waiting ring has the tone of "ready".
//   - "live": the state word is the name of the program, with the
//     state's word when it is too wide or not known.
//   - a failed fade: the failure face.
func overlay(f view.Face, x module.Ctx) view.Face {
	s := x.State
	base, _ := s.Get("base")
	switch {
	case x.Hold > 0:
		f = x.Face(state.New(base))
		f.Hold, f.Badge, f.SubFallback, f.RingTone = x.Hold, view.BadgePower, "", ""
		switch {
		case x.Hold >= 1:
			f.Sub, f.Icon = holdDone, offIcon
		case x.Hold >= 0.5:
			f.Sub = holdSure
		default:
			f.Sub = holdWord
		}
	case s.Name == "fading":
		target, _ := s.Get("target")
		t := x.Face(state.New(target))
		p, _ := s.Num("progress")
		// The icon of the target state, unless "fading" has its own.
		if f.Icon == x.Face(state.State{}).Icon {
			f.Icon = t.Icon
		}
		f.Hold = max(p, minRing)
		f.RingTone = t.Tone
	case s.Name == "starting":
		f.RingTone = x.Face(state.New("ready")).Tone
	case s.Name == "live":
		if app := jsfmt.Trim(s.Values["app"]); app != "" {
			f.Sub, f.SubFallback = app, f.Sub
		}
	}
	if s.Bool("failed") {
		f.Warn = true
	}
	return f
}

// offIcon is the crossed-out camera of a hold that turned the power off.
var offIcon = func() *theme.Icon {
	i, _ := theme.IconOf("camera-off")
	return &i
}()
