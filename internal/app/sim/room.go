// Package sim is a simulator of Dan's play room: the Denon receiver,
// the projector, the Sky puck, the Blu-ray player, the Google TV and the
// Switch. It gives the drivers of the denon, cec and ir modules (see
// app.Drivers), so tally runs its normal engine and the real deck with
// no Denon, no CEC bus and no IR unit. `tally sim` is its command line
// (see Main and docs/simulator.md).
//
// A Room models the devices as docs/av-control.md tells: the delays of
// the warm-up and the wake, the Sky puck that leaves the bus in deep
// standby, the Denon that ignores commands just after it turns on. The
// Denon speaks its telnet protocol on 127.0.0.1, so the real Denon
// driver talks to it. The CEC bus and the IR unit are the interfaces of
// their modules. Each change of a device writes one log line, such as
// "room: sky: joins the bus". Control changes the room from outside,
// as a person with the real remotes does.
//
// The package is part of the wiring: it imports the modules, and the
// IR codec driver to read the frames that the IR module sends.
package sim

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/modules/cec"
)

// Timings are the delays of the room.
type Timings struct {
	// DenonDeaf: the Denon ignores commands for this time after it
	// turns on.
	DenonDeaf time.Duration
	// Hotplug: the HDMI link of the Pi drops for this time when the
	// Denon turns on.
	Hotplug time.Duration
	// ProjectorWarm: the projector leaves the bus and warms up for this
	// time after Image View On. ProjectorCool: it reports "cooling" for
	// this time after Standby.
	ProjectorWarm, ProjectorCool time.Duration
	// SkyJoin: after IR Power, the Sky puck joins the bus after this
	// time (from deep standby). SkyOn: it reports "on" after this time.
	SkyJoin, SkyOn time.Duration
	// SkyDeep: the Sky puck goes from light standby to deep standby
	// (it leaves the bus) after this time.
	SkyDeep time.Duration
	// SourceOn and SourceOff: the Blu-ray player, the Google TV and the
	// Switch turn on and off after these times.
	SourceOn, SourceOff time.Duration
}

// DefaultTimings gives the delays of the real room, as the Pi trial
// measured them: the projector warmed up in 76 s, the Blu-ray player
// turned on in 17 s and the Google TV in 12 s, the Sky puck answered
// in about 10 s, and it went to deep standby 331 s after a Standby.
// The projector warm-up is half of the 76 s that CEC reported: the
// picture shows much sooner, and the network control of the projector
// (ESC/VP.net, with the ELPAP10 Wi-Fi unit) can tell "on" sooner.
func DefaultTimings() Timings {
	return Timings{
		DenonDeaf:     3 * time.Second,
		Hotplug:       3 * time.Second,
		ProjectorWarm: 38 * time.Second,
		ProjectorCool: 5 * time.Second,
		SkyJoin:       10 * time.Second,
		SkyOn:         15 * time.Second,
		SkyDeep:       330 * time.Second,
		SourceOn:      15 * time.Second,
		SourceOff:     time.Second,
	}
}

// Faster divides each delay by speed: 4 is four times faster.
func (t Timings) Faster(speed float64) Timings {
	f := func(d time.Duration) time.Duration { return time.Duration(float64(d) / speed) }
	return Timings{
		DenonDeaf: f(t.DenonDeaf), Hotplug: f(t.Hotplug),
		ProjectorWarm: f(t.ProjectorWarm), ProjectorCool: f(t.ProjectorCool),
		SkyJoin: f(t.SkyJoin), SkyOn: f(t.SkyOn), SkyDeep: f(t.SkyDeep),
		SourceOn: f(t.SourceOn), SourceOff: f(t.SourceOff),
	}
}

// Options are the parts of a Room.
type Options struct {
	Clock   clock.Clock
	Timings Timings
	// Log writes one line. nil writes nothing.
	Log func(string)
}

// The CEC power states.
const (
	on      = cec.StateOn
	standby = cec.StateStandby
	warming = cec.StateWarming
	cooling = cec.StateCooling
)

// The logical addresses.
const (
	tvAddr    = 0
	selfAddr  = 1
	audioAddr = 5
	broadcast = 15
)

// device is one CEC device of the room.
type device struct {
	name, path, typ, osd string
	// want is the logical address that the device takes when it is
	// free. la is the address now, or -1: not on the bus.
	want, la int
	power    string
	// waking: the Sky puck took IR Power and wakes.
	waking bool
	// active: the device claims the active source when it turns on.
	active bool
	// sleeps: the device has no light standby. It sleeps off the bus,
	// and only its own power button wakes it (see Room.press). The
	// Switch OLED in its dock is so.
	sleeps bool
	timer  clock.Timer
	gen    int
}

// denonState is the state of the receiver.
type denonState struct {
	on                bool
	input, soundMode  string
	volume, maxVolume float64
	muted             bool
	// deafUntil: the receiver ignores commands until this time.
	deafUntil time.Time
}

// Room is the simulated play room. Make it with New. Its methods are
// safe from any goroutine.
type Room struct {
	clk clock.Clock
	t   Timings
	log func(string)

	mu    sync.Mutex
	devs  []*device
	denon denonState
	// link: the HDMI link of the Pi is up. linkGen stops an old
	// hotplug.
	link    bool
	linkGen int
	// open: the cec module has the bus open; tell gets its reports.
	open bool
	tell func(cec.Report)
	// out are the reports to tell, and pushes the lines to push to the
	// Denon's client, in order. deliver sends them out of mu.
	out    []cec.Report
	pushes []string
	push   func(lines []string)
	// ir is the press that the IR unit sends now.
	ir irPress
	// server is the telnet server of the Denon, and drop drops its
	// client.
	server *denonServer
	drop   func()

	// tellMu keeps the reports and the pushes in order.
	tellMu sync.Mutex
}

// New gives the room with all devices off: the Denon in standby on the
// input AUX2 (the PC), the projector in standby, the Blu-ray player and
// the Google TV in standby on the bus, the Sky puck in deep standby,
// and the Switch asleep off the bus.
func New(o Options) *Room {
	log := o.Log
	if log == nil {
		log = func(string) {}
	}
	r := &Room{clk: o.Clock, t: o.Timings, log: func(s string) { log("room: " + s) }, link: true}
	r.denon = denonState{input: "AUX2", soundMode: "STEREO", volume: 25.5, maxVolume: 98}
	r.devs = []*device{
		{name: "projector", path: "0.0.0.0", typ: "tv", want: tvAddr, la: tvAddr, power: standby},
		{name: "denon", path: "1.0.0.0", typ: "audio", osd: "AVR-X2300W", want: audioAddr, la: audioAddr, power: standby},
		{name: "sky", path: "1.1.0.0", typ: "playback", osd: "Sky", want: 4, la: -1, power: standby, active: true},
		{name: "bluray", path: "1.3.0.0", typ: "playback", osd: "BD", want: 8, la: 8, power: standby},
		{name: "switch", path: "1.4.0.0", typ: "playback", osd: "NintendoSwitch", want: 11, la: -1, power: standby, active: true, sleeps: true},
		{name: "googletv", path: "1.5.0.0", typ: "playback", osd: "Play Room TV", want: 12, la: 12, power: standby},
	}
	return r
}

// dev gives the device with the name, or nil.
func (r *Room) dev(name string) *device {
	for _, d := range r.devs {
		if d.name == name {
			return d
		}
	}
	return nil
}

// at gives the device at a logical address, or nil.
func (r *Room) at(la int) *device {
	for _, d := range r.devs {
		if d.la >= 0 && d.la == la {
			return d
		}
	}
	return nil
}

// lock takes mu. unlock frees it and sends the reports and pushes that
// the change made.
func (r *Room) lock() { r.mu.Lock() }

func (r *Room) unlock() {
	r.mu.Unlock()
	r.tellMu.Lock()
	defer r.tellMu.Unlock()
	r.mu.Lock()
	out, lines, tell, push := r.out, r.pushes, r.tell, r.push
	r.out, r.pushes = nil, nil
	if !r.open {
		tell = nil
	}
	r.mu.Unlock()
	if tell != nil {
		for _, rep := range out {
			tell(rep)
		}
	}
	if push != nil && len(lines) > 0 {
		push(lines)
	}
}

// report queues a report for the cec module. The caller has mu.
func (r *Room) report(rep cec.Report) {
	if r.open {
		r.out = append(r.out, rep)
	}
}

// after runs f after d, with mu, unless the device changes first. The
// caller has mu.
func (r *Room) after(d *device, wait time.Duration, f func()) {
	if d.timer != nil {
		d.timer.Stop()
	}
	d.gen++
	gen := d.gen
	d.timer = r.clk.AfterFunc(wait, func() {
		r.lock()
		defer r.unlock()
		if d.gen == gen {
			d.timer = nil
			f()
		}
	})
}

// still stops the timer of the device. The caller has mu.
func (r *Room) still(d *device) {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.gen++
}

// join puts a device on the bus at a free logical address, and tells
// its path, as a device that claims an address does. The caller has mu.
func (r *Room) join(d *device) {
	if d.la >= 0 {
		return
	}
	la := -1
	if r.at(d.want) == nil {
		la = d.want
	} else {
		// The playback addresses, in the order a device takes them.
		for _, p := range [...]int{4, 8, 11} {
			if r.at(p) == nil {
				la = p
				break
			}
		}
	}
	if la < 0 {
		r.log(d.name + ": finds no free logical address and stays off the bus")
		return
	}
	d.la = la
	r.log(d.name + ": joins the bus at logical address " + strconv.Itoa(la))
	if r.link {
		r.report(cec.Report{Kind: cec.PathReport, From: la, Path: d.path, Type: d.typ})
	}
}

// leave takes a device off the bus. The caller has mu.
func (r *Room) leave(d *device, why string) {
	if d.la < 0 {
		return
	}
	d.la = -1
	r.log(d.name + ": " + why + " (leaves the bus)")
}

// setPower changes the power of a device and logs it. The caller has
// mu.
func (r *Room) setPower(d *device, power, what string) {
	d.power = power
	r.log(d.name + ": " + what)
	if power == on && d.active && r.link && d.la >= 0 {
		r.report(cec.Report{Kind: cec.ActiveReport, Path: d.path})
	}
}

// turnOn turns a device on, as its power-on key or its remote does. The
// caller has mu.
func (r *Room) turnOn(d *device) {
	switch d.name {
	case "projector":
		switch d.power {
		case standby:
			r.leave(d, "warms up")
			d.power = warming
			r.after(d, r.t.ProjectorWarm, func() {
				r.join(d)
				r.setPower(d, on, "on")
			})
		case cooling:
			r.log("projector: ignores on (it cools down)")
		}
	case "sky":
		if d.power != on {
			r.skyWake(d)
		}
	case "denon":
		r.denonOn()
	default:
		switch {
		case d.power == on || d.power == warming:
		case d.la < 0:
			r.join(d)
			fallthrough
		default:
			d.power = warming
			r.log(d.name + ": warms up")
			r.after(d, r.t.SourceOn, func() { r.setPower(d, on, "on") })
		}
	}
}

// turnOff puts a device in standby, as its own remote does. The caller
// has mu.
func (r *Room) turnOff(d *device) {
	switch d.name {
	case "projector":
		switch d.power {
		case on:
			r.setPower(d, cooling, "cools down")
			r.after(d, r.t.ProjectorCool, func() { r.setPower(d, standby, "standby") })
		case warming:
			r.log("projector: ignores standby (it warms up)")
		}
	case "sky":
		if d.power == on || d.waking {
			r.skyLight(d)
		}
	case "denon":
		r.denonStandby()
	default:
		if d.power != on && d.power != warming {
			return
		}
		r.after(d, r.t.SourceOff, func() {
			if d.sleeps {
				d.power = standby
				r.leave(d, "sleeps")
				return
			}
			r.setPower(d, standby, "standby")
		})
	}
}

// press is the own power button of a device, as a person presses it:
// it turns the device on, also a device that sleeps. The caller has mu.
func (r *Room) press(d *device) {
	if d.sleeps && d.la < 0 && d.power != on {
		r.log(d.name + ": its power button wakes it")
	}
	r.turnOn(d)
}

// deep puts a device in deep standby at once: it leaves the bus. The
// caller has mu.
func (r *Room) deep(d *device) {
	r.still(d)
	d.waking = false
	d.power = standby
	if d.la < 0 {
		r.log(d.name + ": is in deep standby")
		return
	}
	r.leave(d, "deep standby")
}

// skyWake wakes the Sky puck from light or deep standby: it joins the
// bus after SkyJoin, and turns on after SkyOn. The caller has mu.
func (r *Room) skyWake(d *device) {
	if d.waking {
		r.log("sky: ignores power (it wakes up)")
		return
	}
	d.waking = true
	r.log("sky: wakes up")
	if d.la >= 0 {
		r.after(d, r.t.SkyOn, func() { r.skyOn(d) })
		return
	}
	r.after(d, r.t.SkyJoin, func() {
		r.join(d)
		r.after(d, r.t.SkyOn-r.t.SkyJoin, func() { r.skyOn(d) })
	})
}

func (r *Room) skyOn(d *device) {
	d.waking = false
	r.join(d)
	r.setPower(d, on, "on")
}

// skyLight puts the Sky puck in light standby: it stays on the bus,
// and goes to deep standby after SkyDeep. The caller has mu.
func (r *Room) skyLight(d *device) {
	d.waking = false
	r.setPower(d, standby, "light standby (stays on the bus)")
	if d.la < 0 {
		r.join(d)
	}
	r.after(d, r.t.SkyDeep, func() { r.leave(d, "deep standby") })
}

// hotplug drops the HDMI link of the Pi for Hotplug: the bus goes down
// and comes up again. The caller has mu.
func (r *Room) hotplug() {
	r.linkGen++
	gen := r.linkGen
	if r.link {
		r.link = false
		r.log("hdmi: the link of the Pi drops (hotplug)")
		r.report(cec.Report{Kind: cec.Down, Reason: "the HDMI link dropped (hotplug)"})
	}
	r.clk.AfterFunc(r.t.Hotplug, func() {
		r.lock()
		defer r.unlock()
		if gen != r.linkGen || r.link {
			return
		}
		r.link = true
		r.log("hdmi: the link of the Pi is back")
		r.report(up())
	})
}

func up() cec.Report {
	return cec.Report{Kind: cec.Up, Adapter: "/dev/cec0", Self: selfAddr, Path: "1.6.0.0"}
}

// Status gives one line for each device.
func (r *Room) Status() []string {
	r.lock()
	defer r.unlock()
	dn := r.denon
	power := "standby"
	if dn.on {
		power = "on"
	}
	mute := "not muted"
	if dn.muted {
		mute = "muted"
	}
	out := []string{fmt.Sprintf("denon: %s, input %s, volume %s, %s, sound mode %s", power, dn.input,
		strconv.FormatFloat(dn.volume, 'f', -1, 64), mute, dn.soundMode)}
	for _, d := range r.devs {
		if d.name == "denon" {
			continue
		}
		s := d.power
		switch {
		case d.waking:
			s = "wakes up"
		case d.name == "projector" && d.power == warming:
			s = "warms up"
		case d.power == standby && d.la < 0 && d.sleeps:
			s = "asleep"
		case d.power == standby && d.la < 0:
			s = "deep standby"
		case d.power == standby && d.name == "sky":
			s = "light standby"
		}
		if d.la >= 0 {
			s += ", logical address " + strconv.Itoa(d.la)
		} else {
			s += ", not on the bus"
		}
		out = append(out, d.name+": "+s)
	}
	out = append(out, "pc: on (the Pi)")
	if !r.link {
		out = append(out, "hdmi: the link of the Pi is down")
	}
	return out
}

// names gives the names of the devices that Control knows.
func (r *Room) names() []string {
	var out []string
	for _, d := range r.devs {
		out = append(out, d.name)
	}
	return out
}

// Help is the help text of Control.
const Help = `commands:
  status                        show each device
  denon on | off                turn the Denon on, or to standby
  denon input CODE              select an input, such as BD or SAT/CBL
  denon volume N                set the volume, such as 30 or 30.5
  denon mute on | off           mute the Denon, or not
  denon drop                    drop tally's telnet connection
  projector on | off            press the projector's own power key
  sky on | off | deep           the Sky remote's power key (on: from any
                                standby; off: light standby); deep: deep
                                standby now (it leaves the bus)
  bluray | googletv on | off | deep
  switch on | off               the Switch's own power button (on: it
                                wakes from sleep); off: it sleeps and
                                leaves the bus. CEC does not wake it.
  hotplug                       drop the HDMI link of the Pi for a time
  help                          show this text`

// Control changes the room from outside tally, as a person with the
// real remotes does, and gives the reply: for example "sky off" or
// "denon input AUX1". See Help.
func (r *Room) Control(line string) string {
	f := strings.Fields(strings.ToLower(line))
	if len(f) == 0 {
		return ""
	}
	switch f[0] {
	case "help", "?":
		return Help
	case "status":
		return strings.Join(r.Status(), "\n")
	case "hotplug":
		r.lock()
		r.hotplug()
		r.unlock()
		return "ok"
	case "denon":
		return r.controlDenon(f[1:], strings.Fields(line)[1:])
	}
	r.lock()
	d := r.dev(f[0])
	r.unlock()
	if d == nil {
		return "unknown command " + strconv.Quote(f[0]) + ": type help"
	}
	if len(f) != 2 {
		return "usage: " + f[0] + " on | off | deep"
	}
	r.lock()
	defer r.unlock()
	switch f[1] {
	case "on":
		r.press(d)
	case "off", "standby":
		r.turnOff(d)
	case "deep":
		if d.name == "projector" {
			return "the projector has no deep standby"
		}
		r.deep(d)
	default:
		return "usage: " + f[0] + " on | off | deep"
	}
	return "ok"
}

// controlDenon is Control for "denon ...". raw keeps the case of an
// input code.
func (r *Room) controlDenon(f, raw []string) string {
	const usage = "usage: denon on | off | input CODE | volume N | mute on | off | drop"
	if len(f) == 0 {
		return usage
	}
	r.lock()
	defer r.unlock()
	switch {
	case len(f) == 1 && f[0] == "on":
		r.denonOn()
	case len(f) == 1 && (f[0] == "off" || f[0] == "standby"):
		r.denonStandby()
	case len(f) == 1 && f[0] == "drop":
		if r.drop != nil {
			r.drop()
		}
		r.log("denon: drops the telnet client")
	case len(f) == 2 && f[0] == "input":
		r.pushes = append(r.pushes, r.denonSet("SI"+strings.ToUpper(raw[1]))...)
	case len(f) == 2 && f[0] == "volume":
		v, err := strconv.ParseFloat(f[1], 64)
		if err != nil || v < 0 {
			return "usage: denon volume N, such as 30 or 30.5"
		}
		r.pushes = append(r.pushes, r.denonSet("MV"+level(v))...)
	case len(f) == 2 && f[0] == "mute" && slices.Contains([]string{"on", "off"}, f[1]):
		r.pushes = append(r.pushes, r.denonSet("MU"+strings.ToUpper(f[1]))...)
	default:
		return usage
	}
	return "ok"
}
