// Package ir is the IR module: the one infrared (IR) queue of a room,
// its emitters and a library of codes. It gives:
//
//   - the section "ir": the emitters (LIRC devices, such as an MCE USB
//     unit at /dev/lirc0, and their ports) and the target devices (the
//     Sky puck, the screen, ...), each with its protocol and its codes.
//     See check.
//   - the action "ir.send <device> <code> [frames]": send a code of the
//     library to a device.
//   - the action "ir.raw <device> <protocol> <value> [frames]": send a
//     code that is not in the library, such as "rc6-6-28 0x0081A0C",
//     "raw +2664 -888 ..." or "pronto 0000 006D ...".
//   - the source "ir", with the name of an emitter as its argument. It
//     can be left out when the section has one emitter. Its state is
//     "ready", "busy" (it sends) or "absent" (the device is not there).
//     The field "device" is the path of the device.
//   - the command `tally ir learn`: it prints the codes that a remote
//     sends, one line for each press, until Ctrl+C.
//
// The queue has two levels. Each target device has its device lane
// (core, by the device's name): two commands to one device never
// overlap, by IR or any other transport. Then every IR send goes into
// the one IR queue. The emitters are the consumers of the queue: each
// one sends one signal at a time. An MCE unit is one emitter, with one
// transmit engine and a mask for its ports; two units are two emitters.
// A device names the emitters (and ports) that reach it; with two, the
// queue uses the first one that is free. No device owns an emitter.
//
// A missing emitter is the state "absent": the module opens it again
// with backoff. A send to a device with no present emitter fails at
// once.
package ir

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	wire "github.com/danielbodart/tally/driver/ir"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// The names of the module.
const (
	Name   = "ir"
	Source = "ir"
	Send   = "ir.send"
	Raw    = "ir.raw"
)

// The states of an emitter.
const (
	Ready  = "ready"
	Busy   = "busy"
	Absent = "absent"
)

// The protocols of raw codes, beside the protocols of driver/ir.
const (
	ProtoRaw    = "raw"
	ProtoPronto = "pronto"
)

// DefaultDuty is the duty cycle of the carrier, in percent, for a device
// with no "duty", when the emitter can set it.
const DefaultDuty = 50

// ErrGone tells that a device went away, for example when its USB cable
// came out. The module opens it again with backoff.
var ErrGone = errors.New("the device is gone")

// Can is what a device can do.
type Can struct {
	// Send: it sends pulses. Carrier: it sets the carrier. Duty: it
	// sets the duty cycle. Ports: it chooses its ports with a mask.
	// Receive: it receives pulses and spaces.
	Send, Carrier, Duty, Ports, Receive bool
}

// Device is one open LIRC device: the driver. Linux opens /dev/lirc*.
// Its errors wrap ErrGone when the device went away.
type Device interface {
	Can() Can
	// SetCarrier sets the carrier of the next sends, in Hz.
	SetCarrier(hz int) error
	// SetDuty sets the duty cycle of the carrier, in percent.
	SetDuty(percent int) error
	// SetPorts chooses the ports of the next sends: bit 0 is port 1.
	SetPorts(mask uint32) error
	// Transmitters gives the number of ports that SetPorts can choose.
	Transmitters() (int, error)
	// Send sends one frame, and returns when it is out.
	Send(pulses []uint32) error
	// Receive calls each with each received mark (+µs) and space (-µs),
	// until Close or an error. timeout is true for the space at the end
	// of a press.
	Receive(each func(d int, timeout bool)) error
	// Close closes the device. A Receive that waits returns.
	Close() error
}

// Options are the drivers of the module.
type Options struct {
	// Open opens a LIRC device by its path. nil opens none: each emitter
	// stays absent and `tally ir learn` fails. LIRC gives the driver of
	// Linux.
	Open func(path string) (Device, error)
}

// Config is the parsed "ir" section.
type Config struct {
	// Emitters and Targets are in the order of the file.
	Emitters []Emitter
	Targets  []Target
}

// Emitter is one LIRC device that sends.
type Emitter struct {
	Name, Device string
	// Ports are the ports with an emitter lead, from 1. nil: the
	// device sends on its own choice of ports (for the MCE unit, all).
	Ports []int
}

// Target is a device that IR reaches, such as "sky".
type Target struct {
	Name string
	// Routes are the emitters that reach the device, in the order of
	// the file. nil is every emitter, on its ports.
	Routes []Route
	// Protocol is the protocol of the codes that give only a value.
	Protocol string
	// Carrier (Hz) and Frames are 0 for the usual of the protocol. Duty
	// (percent) is 0 for DefaultDuty.
	Carrier, Duty, Frames int
	Codes                 []Code
}

// Route is one emitter that reaches a device, and its ports.
type Route struct {
	Emitter string
	// Ports nil is the ports of the emitter.
	Ports []int
}

// Code is one code of the library: "<device>.<name>".
type Code struct {
	Name, Protocol, Value string
	// Carrier and Frames are 0 for those of the device.
	Carrier, Frames int
}

// New gives the IR module.
func New(o Options) module.Module { return &mod{o: o} }

type mod struct {
	o Options
	// onWait runs after a send waits in the queue: a seam for the
	// tests (export_test.go). nil in tally.
	onWait func()
}

func (*mod) Name() string { return Name }

func (*mod) Provides() module.Provides {
	return module.Provides{Sources: []string{Source}, Actions: []string{Send, Raw}}
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Args: args, Signal: signal}
}

// args gives the names of the emitters: the arguments of the source.
func args(parsed any) map[string][]string {
	c, _ := parsed.(Config)
	names := []string{}
	for _, e := range c.Emitters {
		names = append(names, e.Name)
	}
	return map[string][]string{Source: names}
}

// signal gives a code of the library, for a surface with its own emitter.
func signal(parsed any, device, code string) (module.Signal, error) {
	c, _ := parsed.(Config)
	t := slices.IndexFunc(c.Targets, func(t Target) bool { return t.Name == device })
	if t < 0 {
		return module.Signal{}, errors.New("no device " + strconv.Quote(device) + " in config.ir.devices")
	}
	for _, k := range c.Targets[t].Codes {
		if k.Name == code {
			s, err := encode(k.Protocol, k.Value, 0, cmp.Or(k.Frames, c.Targets[t].Frames))
			return module.Signal{Protocol: k.Protocol, Value: k.Value, Frames: len(s.Frames)}, err
		}
	}
	return module.Signal{}, errors.New("no code " + strconv.Quote(code) + " in config.ir.devices." + device + ".codes")
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

const nameRule = "must be letters, digits, _, . or -"

// check reads the "ir" section:
//
//	"ir": {
//	  "emitters": {"mce": {"device": "/dev/lirc0", "ports": [1, 2]}},
//	  "devices": {
//	    "sky": {
//	      "emitters": {"mce": [1]},
//	      "protocol": "rc6-6-28", "frames": 3,
//	      "codes": {"power": {"code": "0x0081A0C", "frames": 5}, "home": "0x0081ACC"}
//	    }
//	  }
//	}
//
// An emitter's "ports" are the ports with a lead; without them the
// device chooses (the MCE unit sends on all). A device's "emitters"
// give the emitters that reach it, each with its ports ([] is all the
// emitter's ports); without them, every emitter reaches it. A code is
// a value in the device's "protocol", or an object with "code" and
// optional "protocol", "carrier" and "frames". A protocol is one of
// driver/ir (rc6-6-28, nec, sirc-12, ...), "raw" (marks and spaces in
// µs) or "pronto" (Pronto hex). "carrier" is in Hz, "duty" in percent.
func check(o *jsonx.Object, _ module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.ir"
	o = jsonx.Obj(o, path, "emitters", "devices")
	em, ok := o.Get("emitters").(*jsonx.Object)
	if !ok || em.Len() == 0 {
		jsonx.Fail(path+".emitters", `must be an object from a name to an emitter, such as {"mce": {"device": "/dev/lirc0"}}`)
	}
	c := Config{}
	byName := map[string]Emitter{}
	for _, name := range em.Keys() {
		p := path + ".emitters." + name
		if !nameRE.MatchString(name) {
			jsonx.Fail(p, nameRule+", such as \"mce\"")
		}
		eo := jsonx.Obj(em.Get(name), p, "device", "ports")
		e := Emitter{Name: name, Device: jsonx.Str(eo.Get("device"), p+".device")}
		if e.Device == "" {
			jsonx.Fail(p+".device", `must be the path of a LIRC device, such as "/dev/lirc0"`)
		}
		if v := eo.Get("ports"); jsonx.Defined(v) {
			e.Ports = ports(v, p+".ports", nil)
			if len(e.Ports) == 0 {
				jsonx.Fail(p+".ports", "must list at least one port; leave it out for the device's own choice")
			}
		}
		c.Emitters = append(c.Emitters, e)
		byName[name] = e
	}
	if v := o.Get("devices"); jsonx.Defined(v) {
		do := names(v, path+".devices")
		for _, name := range do.Keys() {
			c.Targets = append(c.Targets, target(do.Get(name), path+".devices."+name, name, byName))
		}
	}
	return c, nil
}

// names checks that v is an object from names to values.
func names(v any, path string) *jsonx.Object {
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object")
	}
	return o
}

// ports reads a list of port numbers, from 1 to 32, each once. When of
// is not nil, each port must be in it.
func ports(v any, path string, of []int) []int {
	l, ok := v.([]any)
	if !ok {
		jsonx.Fail(path, "must be a list of port numbers, such as [1, 2]")
	}
	out := []int{}
	for i, x := range l {
		pp := path + "[" + strconv.Itoa(i) + "]"
		n := jsonx.Whole(x, pp, 1, 32, "ports")
		if slices.Contains(out, n) {
			jsonx.Fail(pp, "port "+strconv.Itoa(n)+" is in the list two times")
		}
		if of != nil && !slices.Contains(of, n) {
			jsonx.Fail(pp, "the emitter has no port "+strconv.Itoa(n)+"; its ports are "+join(of))
		}
		out = append(out, n)
	}
	return out
}

func join(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

// target reads one device of the section.
func target(v any, p, name string, emitters map[string]Emitter) Target {
	if !nameRE.MatchString(name) {
		jsonx.Fail(p, nameRule+", such as \"sky\"")
	}
	o := jsonx.Obj(v, p, "emitters", "protocol", "carrier", "duty", "frames", "codes")
	t := Target{Name: name}
	if rv := o.Get("emitters"); jsonx.Defined(rv) {
		ro := names(rv, p+".emitters")
		if ro.Len() == 0 {
			jsonx.Fail(p+".emitters", "must name at least one emitter; leave it out for every emitter")
		}
		for _, en := range ro.Keys() {
			e, ok := emitters[en]
			if !ok {
				jsonx.Fail(p+".emitters."+en, "no emitter "+strconv.Quote(en)+" in config.ir.emitters")
			}
			r := Route{Emitter: en, Ports: ports(ro.Get(en), p+".emitters."+en, e.Ports)}
			if len(r.Ports) == 0 {
				r.Ports = nil
			}
			if r.Ports != nil && e.Ports == nil {
				jsonx.Fail(p+".emitters."+en, "the emitter "+strconv.Quote(en)+" lists no ports; give its \"ports\" first")
			}
			t.Routes = append(t.Routes, r)
		}
	}
	if pv := o.Get("protocol"); jsonx.Defined(pv) {
		t.Protocol = jsonx.Str(pv, p+".protocol")
		protocol(t.Protocol, p+".protocol")
	}
	t.Carrier = carrier(o.Get("carrier"), p+".carrier")
	if dv := o.Get("duty"); jsonx.Defined(dv) {
		t.Duty = jsonx.Whole(dv, p+".duty", 1, 99, "percent")
	}
	t.Frames = frames(o.Get("frames"), p+".frames")
	if cv := o.Get("codes"); jsonx.Defined(cv) {
		co := names(cv, p+".codes")
		for _, cn := range co.Keys() {
			t.Codes = append(t.Codes, code(co.Get(cn), p+".codes."+cn, cn, t))
		}
	}
	return t
}

func carrier(v any, path string) int {
	if !jsonx.Defined(v) {
		return 0
	}
	return jsonx.Whole(v, path, 20000, 100000, "Hz")
}

func frames(v any, path string) int {
	if !jsonx.Defined(v) {
		return 0
	}
	return jsonx.Whole(v, path, 1, 20, "frames")
}

// protocol fails a protocol name that is not known.
func protocol(s, path string) {
	if s == ProtoRaw || s == ProtoPronto {
		return
	}
	if _, err := wire.ParseProtocol(s); err != nil {
		jsonx.Fail(path, "must be one of "+strings.Join(wire.Names(), ", ")+", "+ProtoRaw+" or "+ProtoPronto)
	}
}

// code reads one code of a device.
func code(v any, p, name string, t Target) Code {
	if !nameRE.MatchString(name) {
		jsonx.Fail(p, nameRule+", such as \"power\"")
	}
	c := Code{Name: name, Protocol: t.Protocol}
	valuePath := p
	if s, ok := v.(string); ok {
		c.Value = s
	} else {
		o := jsonx.Obj(v, p, "code", "protocol", "carrier", "frames")
		valuePath = p + ".code"
		c.Value = jsonx.Str(o.Get("code"), valuePath)
		if pv := o.Get("protocol"); jsonx.Defined(pv) {
			c.Protocol = jsonx.Str(pv, p+".protocol")
			protocol(c.Protocol, p+".protocol")
		}
		c.Carrier = carrier(o.Get("carrier"), p+".carrier")
		c.Frames = frames(o.Get("frames"), p+".frames")
	}
	if c.Protocol == "" {
		jsonx.Fail(p, `has no protocol: give the device a "protocol", or the code {"protocol": ..., "code": ...}`)
	}
	if _, err := encode(c.Protocol, c.Value, 0, 1); err != nil {
		jsonx.Fail(valuePath, strings.TrimPrefix(err.Error(), "ir: "))
	}
	return c
}

// encode gives the signal of a code: n frames (n < 1 is the usual of
// the protocol), on carrier (0 is the usual of the protocol).
func encode(protocol, value string, carrier, n int) (wire.Signal, error) {
	var s wire.Signal
	switch protocol {
	case ProtoRaw:
		p, err := wire.ParseRaw(value)
		if err != nil {
			return s, err
		}
		s = wire.Repeat(p, 38000, n, wire.RawGap)
	case ProtoPronto:
		p, err := wire.ParsePronto(value)
		if err != nil {
			return s, err
		}
		s = p.Signal(n)
	default:
		c, err := wire.ParseCode(protocol, value)
		if err != nil {
			return s, err
		}
		if s, err = c.Signal(n); err != nil {
			return s, err
		}
	}
	if carrier > 0 {
		s.Carrier = carrier
	}
	return s, nil
}

// Samples are sample states of the source, for `tally render`.
func (*mod) Samples(src string) []module.Sample {
	if src != Source {
		return nil
	}
	at := func(name string) state.State { return state.New(name, "device", "/dev/lirc0") }
	return []module.Sample{
		{Name: Ready, State: at(Ready)},
		{Name: Busy, State: at(Busy)},
		{Name: Absent, State: at(Absent)},
	}
}

func (m *mod) Mount(h module.Host, parsed any) func() {
	c, _ := parsed.(Config)
	mt := newMounted(h, c, m.o.Open)
	mt.q.onWait = m.onWait
	h.Source(Source, source{mt})
	h.Action(Send, sendAction{mt})
	h.Action(Raw, rawAction{mt})
	return mt.stop
}

// mounted is the module on one host.
type mounted struct {
	h       module.Host
	q       *queue
	targets map[string]*Target
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func newMounted(h module.Host, c Config, open func(string) (Device, error)) *mounted {
	ctx, cancel := context.WithCancel(context.Background())
	mt := &mounted{h: h, q: &queue{}, targets: map[string]*Target{}, ctx: ctx, cancel: cancel}
	for _, e := range c.Emitters {
		mt.q.emitters = append(mt.q.emitters, &emitter{mt: mt, Emitter: e, emits: map[int]func(state.State){}})
	}
	for i := range c.Targets {
		t := &c.Targets[i]
		mt.targets[t.Name] = t
	}
	if open != nil {
		for _, e := range mt.q.emitters {
			mt.wg.Add(1)
			// The emitter's own goroutine: it does not count as work,
			// only its posts do.
			go func() {
				defer mt.wg.Done()
				e.run(ctx, open)
			}()
		}
	}
	return mt
}

// stop ends the emitters, and waits for their goroutines.
func (mt *mounted) stop() {
	mt.cancel()
	mt.q.closeAll()
	mt.wg.Wait()
}

// emitter gives the emitter of the source's arguments: the name, or
// none when there is one emitter.
func (mt *mounted) emitter(args []string) (*emitter, error) {
	es := mt.q.emitters
	switch {
	case len(args) == 0 && len(es) == 1:
		return es[0], nil
	case len(args) == 0:
		return nil, errors.New("more than one emitter: give the name of one")
	case len(args) > 1:
		return nil, errors.New("takes one argument, the name of an emitter")
	}
	for _, e := range es {
		if e.Name == args[0] {
			return e, nil
		}
	}
	return nil, errors.New("no emitter " + strconv.Quote(args[0]) + " in the \"ir\" section")
}

// target gives a device of the section by name.
func (mt *mounted) target(name string) (*Target, error) {
	if t := mt.targets[name]; t != nil {
		return t, nil
	}
	return nil, errors.New("no device " + strconv.Quote(name) + " in the \"ir\" section")
}

// frameArg reads the optional argument of the number of frames.
func frameArg(args []string) (int, error) {
	if len(args) == 0 {
		return 0, nil
	}
	if len(args) > 1 {
		return 0, errors.New("too many arguments")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > 20 {
		return 0, errors.New("frames " + strconv.Quote(args[0]) + " must be a whole number from 1 to 20")
	}
	return n, nil
}

// sendAction is "ir.send <device> <code> [frames]".
type sendAction struct{ mt *mounted }

func (a sendAction) Do(ctx context.Context, _ core.Exec, args []string) core.Result {
	if len(args) < 2 {
		return failed(Send, errors.New("needs a device and a code, such as \"sky power\""))
	}
	t, err := a.mt.target(args[0])
	if err != nil {
		return failed(Send, err)
	}
	i := slices.IndexFunc(t.Codes, func(c Code) bool { return c.Name == args[1] })
	if i < 0 {
		return failed(Send, errors.New("the device "+strconv.Quote(t.Name)+" has no code "+strconv.Quote(args[1])))
	}
	n, err := frameArg(args[2:])
	if err != nil {
		return failed(Send, err)
	}
	c := t.Codes[i]
	return a.mt.send(ctx, Send, t, c.Protocol, c.Value, first(c.Carrier, t.Carrier), first(n, c.Frames, t.Frames))
}

// rawAction is "ir.raw <device> <protocol> <value> [frames]".
type rawAction struct{ mt *mounted }

func (a rawAction) Do(ctx context.Context, _ core.Exec, args []string) core.Result {
	if len(args) < 3 {
		return failed(Raw, errors.New("needs a device, a protocol and a value, such as \"sky rc6-6-28 0x0081A0C\""))
	}
	t, err := a.mt.target(args[0])
	if err != nil {
		return failed(Raw, err)
	}
	n, err := frameArg(args[3:])
	if err != nil {
		return failed(Raw, err)
	}
	return a.mt.send(ctx, Raw, t, args[1], args[2], t.Carrier, first(n, t.Frames))
}

// first gives the first number that is not 0.
func first(ns ...int) int {
	for _, n := range ns {
		if n != 0 {
			return n
		}
	}
	return 0
}

func failed(name string, err error) core.Result {
	return core.Result{Name: name, Code: 1, Stderr: err.Error()}
}

// send sends one press to a device: it takes the device's lane, then an
// emitter from the IR queue.
func (mt *mounted) send(ctx context.Context, name string, t *Target, protocol, value string, carrier, n int) core.Result {
	sig, err := encode(protocol, value, carrier, n)
	if err != nil {
		return failed(name, errors.New(strings.TrimPrefix(err.Error(), "ir: ")))
	}
	release, err := mt.h.DeviceLane(t.Name).Acquire(ctx)
	if err != nil {
		return failed(name, err)
	}
	defer release()
	if err := mt.q.send(ctx, mt.routes(t), sig, t.Duty); err != nil {
		return failed(name, err)
	}
	// IR has no way back: the device does not tell that it took the code.
	return core.Result{Name: name, Unchecked: true}
}

// routes gives the emitters that reach a device, with their masks.
func (mt *mounted) routes(t *Target) []route {
	var out []route
	for _, e := range mt.q.emitters {
		if t.Routes == nil {
			out = append(out, route{e: e, mask: mask(e.Ports)})
			continue
		}
		for _, r := range t.Routes {
			if r.Emitter != e.Name {
				continue
			}
			ps := r.Ports
			if ps == nil {
				ps = e.Ports
			}
			out = append(out, route{e: e, mask: mask(ps)})
		}
	}
	// The order of the device's routes is the order of preference.
	if t.Routes != nil {
		slices.SortStableFunc(out, func(a, b route) int {
			return slices.IndexFunc(t.Routes, func(r Route) bool { return r.Emitter == a.e.Name }) -
				slices.IndexFunc(t.Routes, func(r Route) bool { return r.Emitter == b.e.Name })
		})
	}
	return out
}

// mask gives the mask of ports; 0 for none, which leaves the device's
// own choice.
func mask(ports []int) uint32 {
	var m uint32
	for _, p := range ports {
		m |= 1 << (p - 1)
	}
	return m
}

// source is the "ir" source: the state of one emitter.
type source struct{ mt *mounted }

func (src source) Open(env core.Env, emit func(state.State)) core.Handle {
	e, err := src.mt.emitter(env.Args)
	if err != nil {
		env.Log(core.SourceRef{Name: Source, Args: env.Args}.String() + ": " + err.Error())
		emit(state.New(Absent))
		return handle{}
	}
	id := e.next
	e.next++
	e.emits[id] = emit
	emit(e.state())
	return handle{close: func() { delete(e.emits, id) }}
}

// handle is an open "ir" source. The emitter tells of its changes by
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
