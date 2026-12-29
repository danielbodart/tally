package ir_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	wire "github.com/danielbodart/tally/driver/ir"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/modules/ir/lirctest"
	"github.com/danielbodart/tally/internal/state"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// room is Dan's play room: one MCE unit with two ports. Port 1 is on
// the Sky puck, port 2 on the screen.
const room = `{
  "emitters": {"mce": {"device": "/dev/lirc0", "ports": [1, 2]}},
  "devices": {
    "sky": {
      "emitters": {"mce": [1]},
      "protocol": "rc6-6-28", "frames": 3,
      "codes": {"power": {"code": "0x0081A0C", "frames": 5}, "home": "0x0081ACC", "play-pause": "0x008163E"}
    },
    "screen": {"emitters": {"mce": [2]}, "protocol": "nec", "codes": {"down": "0x04F1", "up": "0x04F2"}}
  }
}`

// parse checks an "ir" section.
func parse(t *testing.T, text string) (any, error) {
	t.Helper()
	v, err := jsonx.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return ir.New(ir.Options{}).Section().Check(v.(*jsonx.Object), module.CheckEnv{})
}

func mustParse(t *testing.T, text string) any {
	t.Helper()
	c, err := parse(t, text)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// rig is the module on a modtest host, over fake devices.
type rig struct {
	t      *testing.T
	h      *modtest.Host
	mu     sync.Mutex
	states map[string]chan state.State
	waits  chan struct{}
}

func newRig(t *testing.T, section string, devs ...*lirctest.Device) *rig {
	t.Helper()
	g := &rig{t: t, h: modtest.New(t0), states: map[string]chan state.State{}, waits: make(chan struct{}, 64)}
	m := ir.New(ir.Options{Open: lirctest.NewBus(devs...).Open})
	ir.OnWait(m, func() { g.waits <- struct{}{} })
	parsed := mustParse(t, section)
	g.h.Mount(m, parsed)
	for _, e := range parsed.(ir.Config).Emitters {
		c := make(chan state.State, 64)
		g.states[e.Name] = c
		g.h.OnLoop(func() {
			g.h.Watch(core.SourceRef{Name: ir.Source, Args: []string{e.Name}}, func(st state.State) { c <- st })
		})
	}
	t.Cleanup(g.h.Close)
	return g
}

// await waits until the emitter's source gives the state name.
func (g *rig) await(emitter, name string) state.State {
	g.t.Helper()
	for st := range g.states[emitter] {
		if st.Name == name {
			return st
		}
	}
	return state.State{}
}

// run runs an action from the test goroutine.
func (g *rig) run(name string, args ...string) core.Result {
	return g.h.Run(core.ActionRef{Name: name, Args: args})
}

// async runs an action in its own goroutine. The result comes on the
// channel.
func (g *rig) async(name string, args ...string) <-chan core.Result {
	c := make(chan core.Result, 1)
	go func() { c <- g.run(name, args...) }()
	return c
}

func skyPulses(t *testing.T, value string) []uint32 {
	t.Helper()
	c, err := wire.ParseCode("rc6-6-28", value)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := c.Frame()
	return f
}

func yield() <-chan struct{} {
	done := make(chan struct{})
	go close(done)
	return done
}

// auto moves the clock by a second each time a timer waits, until the
// end of the test: for tests of the order of sends, not of their times.
func (g *rig) auto() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-yield():
			}
			if g.h.FakeClock().Pending() > 0 {
				g.h.Advance(time.Second)
			}
		}
	}()
	g.t.Cleanup(func() {
		close(stop)
		<-done
	})
}

// advanceGap waits until a send sets the timer of its gap, then moves
// the clock by d.
func (g *rig) advanceGap(before int, d time.Duration) {
	for g.h.TimersSet() == before {
		<-yield()
	}
	g.h.Advance(d)
}

func TestTheRoomChecks(t *testing.T) {
	c := mustParse(t, room).(ir.Config)
	if len(c.Emitters) != 1 || c.Emitters[0].Device != "/dev/lirc0" || !slices.Equal(c.Emitters[0].Ports, []int{1, 2}) {
		t.Errorf("emitters %+v", c.Emitters)
	}
	if len(c.Targets) != 2 || c.Targets[0].Name != "sky" || c.Targets[0].Frames != 3 || len(c.Targets[0].Codes) != 3 {
		t.Fatalf("targets %+v", c.Targets)
	}
	if p := c.Targets[0].Codes[0]; p.Name != "power" || p.Frames != 5 || p.Protocol != "rc6-6-28" || p.Value != "0x0081A0C" {
		t.Errorf("power %+v", p)
	}
	if r := c.Targets[1].Routes; len(r) != 1 || r[0].Emitter != "mce" || !slices.Equal(r[0].Ports, []int{2}) {
		t.Errorf("screen routes %+v", r)
	}
}

func TestCheckErrors(t *testing.T) {
	for in, want := range map[string]string{
		`{}`:                                    `config.ir.emitters: must be an object from a name to an emitter, such as {"mce": {"device": "/dev/lirc0"}}`,
		`{"emitters": {"mce": {}}}`:             `config.ir.emitters.mce.device: must be a string`,
		`{"emitters": {"mce": {"device": ""}}}`: `config.ir.emitters.mce.device: must be the path of a LIRC device, such as "/dev/lirc0"`,
		`{"emitters": {"a b": {"device": "/dev/lirc0"}}}`:                                                                                  `config.ir.emitters.a b: must be letters, digits, _, . or -, such as "mce"`,
		`{"emitters": {"mce": {"device": "/dev/lirc0", "ports": [1, 1]}}}`:                                                                 `config.ir.emitters.mce.ports[1]: port 1 is in the list two times`,
		`{"emitters": {"mce": {"device": "/dev/lirc0", "ports": [0]}}}`:                                                                    `config.ir.emitters.mce.ports[0]: must be from 1 to 32`,
		`{"emitters": {"mce": {"device": "/dev/lirc0", "ports": []}}}`:                                                                     `config.ir.emitters.mce.ports: must list at least one port; leave it out for the device's own choice`,
		`{"emitters": {"mce": {"device": "/dev/lirc0", "mask": 3}}}`:                                                                       `config.ir.emitters.mce.mask: unknown field; expected one of device, ports`,
		`{"emitters": {"mce": {"device": "/dev/lirc0", "ports": [1]}}, "devices": {"sky": {"emitters": {"mce": [2]}}}}`:                    `config.ir.devices.sky.emitters.mce[0]: the emitter has no port 2; its ports are 1`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"emitters": {"mce": [2]}}}}`:                                  `config.ir.devices.sky.emitters.mce: the emitter "mce" lists no ports; give its "ports" first`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"emitters": {"usb": []}}}}`:                                   `config.ir.devices.sky.emitters.usb: no emitter "usb" in config.ir.emitters`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"emitters": {}}}}`:                                            `config.ir.devices.sky.emitters: must name at least one emitter; leave it out for every emitter`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"protocol": "rc7"}}}`:                                         `config.ir.devices.sky.protocol: must be one of rc6-0-16, rc6-6-20, rc6-6-24, rc6-6-28, rc6-6-32, nec, necx, nec32, sirc-12, sirc-15, sirc-20, raw or pronto`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"codes": {"power": "0x1"}}}}`:                                 `config.ir.devices.sky.codes.power: has no protocol: give the device a "protocol", or the code {"protocol": ..., "code": ...}`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"protocol": "rc6-6-28", "codes": {"power": "0x10000000"}}}}`:  `config.ir.devices.sky.codes.power: 0x10000000 does not fit rc6-6-28`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"protocol": "rc6-6-28", "codes": {"power": {"code": "x"}}}}}`: `config.ir.devices.sky.codes.power.code: "x" is not a number such as 0x0081A0C`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"codes": {"power": {"protocol": "raw", "code": "1 2"}}}}}`:    `config.ir.devices.sky.codes.power.code: a raw code must end with a mark: give an odd number of values`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"carrier": 5}}}`:                                              `config.ir.devices.sky.carrier: must be from 20000 to 100000`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"frames": 2.5}}}`:                                             `config.ir.devices.sky.frames: must be a whole number of frames`,
		`{"emitters": {"mce": {"device": "/dev/lirc0"}}, "devices": {"sky": {"duty": 100}}}`:                                               `config.ir.devices.sky.duty: must be from 1 to 99`,
	} {
		_, err := parse(t, in)
		if err == nil || err.Error() != want {
			t.Errorf("%s:\n got %v\nwant %s", in, err, want)
		}
	}
}

// ir.send sends the code's frames on the device's port, at the carrier
// of the protocol, with the gap between the frames on the clock.
func TestSendPower(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	before := g.h.TimersSet()
	res := g.async(ir.Send, "sky", "power")
	for i := range 4 {
		<-d.Started()
		g.advanceGap(before+i, 100*time.Millisecond)
	}
	if r := <-res; r.Failed() {
		t.Fatalf("%+v", r)
	}
	sent := d.Sent()
	if len(sent) != 5 {
		t.Fatalf("%d frames", len(sent))
	}
	want := skyPulses(t, "0x0081A0C")
	for i, s := range sent {
		if s.Carrier != 36000 || s.Mask != 1 || !slices.Equal(s.Pulses, want) {
			t.Errorf("frame %d: %+v", i, s)
		}
	}
	if g.h.Logs()[0] != "ir mce: /dev/lirc0 is ready" {
		t.Error("no ready log")
	}
}

// A code with no frames of its own takes the device's frames; an
// argument wins over both.
func TestFrames(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	g.auto()
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"sky", "home"}, 3},
		{[]string{"sky", "home", "1"}, 1},
		{[]string{"sky", "power", "2"}, 2},
		{[]string{"screen", "down"}, 1},
	} {
		n := len(d.Sent())
		if r := g.run(ir.Send, c.args...); r.Failed() {
			t.Fatalf("%v: %+v", c.args, r)
		}
		if got := len(d.Sent()) - n; got != c.want {
			t.Errorf("%v: %d frames, want %d", c.args, got, c.want)
		}
	}
	// The screen is NEC on port 2: 38 kHz.
	last := d.Sent()[len(d.Sent())-1]
	if last.Carrier != 38000 || last.Mask != 2 || len(last.Pulses) != 67 {
		t.Errorf("screen %+v", last)
	}
}

func TestSendErrors(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{ir.Send, []string{"sky"}, `needs a device and a code, such as "sky power"`},
		{ir.Send, []string{"tv", "power"}, `no device "tv" in the "ir" section`},
		{ir.Send, []string{"sky", "mute"}, `the device "sky" has no code "mute"`},
		{ir.Send, []string{"sky", "power", "0"}, `frames "0" must be a whole number from 1 to 20`},
		{ir.Send, []string{"sky", "power", "1", "2"}, `too many arguments`},
		{ir.Raw, []string{"sky", "rc6-6-28"}, `needs a device, a protocol and a value, such as "sky rc6-6-28 0x0081A0C"`},
		{ir.Raw, []string{"sky", "rc7", "0x1"}, `unknown protocol "rc7"; expected one of rc6-0-16, rc6-6-20, rc6-6-24, rc6-6-28, rc6-6-32, nec, necx, nec32, sirc-12, sirc-15, sirc-20`},
		{ir.Raw, []string{"sky", "raw", "1 2"}, `a raw code must end with a mark: give an odd number of values`},
	} {
		r := g.run(c.name, c.args...)
		if !r.Failed() || r.Stderr != c.want || r.Name != c.name {
			t.Errorf("%s %v: %+v, want %s", c.name, c.args, r, c.want)
		}
	}
	if len(d.Sent()) != 0 {
		t.Errorf("sent %v", d.Sent())
	}
}

// ir.raw sends a code that is not in the library, in any protocol, on
// the device's ports.
func TestRaw(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	g.auto()
	for _, c := range []struct {
		args    []string
		carrier int
		pulses  []uint32
	}{
		{[]string{"screen", "rc6-6-28", "0x0081A0C", "1"}, 36000, skyPulses(t, "0x0081A0C")},
		{[]string{"screen", "raw", "+900 -450 +900"}, 38000, []uint32{900, 450, 900}},
		{[]string{"screen", "pronto", "0000 006D 0001 0000 0010 0020"}, 38029, []uint32{421}},
	} {
		if r := g.run(ir.Raw, c.args...); r.Failed() {
			t.Fatalf("%v: %+v", c.args, r)
		}
		s := d.Sent()[len(d.Sent())-1]
		if s.Carrier != c.carrier || s.Mask != 2 || !slices.Equal(s.Pulses, c.pulses) {
			t.Errorf("%v: %+v", c.args, s)
		}
		<-d.Started()
	}
}

// With no device, the emitter is absent, and a send fails at once. The
// module opens the device again with backoff; then it is ready.
func TestAbsentThenPlugged(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	d.Unplug()
	g := newRig(t, room, d)
	if st := g.await("mce", ir.Absent); st.Values["device"] != "/dev/lirc0" {
		t.Errorf("state %+v", st)
	}
	for len(g.h.Logs()) == 0 {
		<-yield()
	}
	r := g.run(ir.Send, "sky", "home", "1")
	if !r.Failed() || r.Stderr != "the IR emitter mce (/dev/lirc0) is absent" {
		t.Errorf("%+v", r)
	}
	d.Plug()
	g.advanceGap(0, time.Second)
	g.await("mce", ir.Ready)
	if r := g.run(ir.Send, "sky", "home", "1"); r.Failed() {
		t.Errorf("%+v", r)
	}
}

// An unplug while it is ready makes it absent, and it comes back.
func TestUnplugAndBack(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	d.Unplug()
	g.await("mce", ir.Absent)
	d.Plug()
	g.advanceGap(0, time.Second)
	g.await("mce", ir.Ready)
	logs := g.h.Logs()
	want := []string{"ir mce: /dev/lirc0 is ready", "ir mce: /dev/lirc0 is gone"}
	if len(logs) < 2 || !slices.Equal(logs[:2], want) {
		t.Errorf("logs %q", logs)
	}
	if d.Opens() < 2 {
		t.Errorf("%d opens", d.Opens())
	}
}

// A send shows "busy" on the emitter while it sends.
func TestBusy(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	d.Gate()
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	res := g.async(ir.Send, "screen", "down")
	g.await("mce", ir.Busy)
	d.Pass()
	<-res
	g.await("mce", ir.Ready)
}

// Two devices send at the same time: both go through the one IR queue,
// in order, and never overlap on the emitter. A send to a device that
// is busy keeps its order behind it.
func TestOneQueue(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	d.Gate()
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	g.auto()
	a := g.async(ir.Send, "sky", "home", "1")
	<-d.Started()
	b := g.async(ir.Send, "screen", "down")
	<-g.waits
	c := g.async(ir.Send, "sky", "play-pause", "1")
	// While the Sky send runs, it holds the Sky's device lane.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.h.DeviceLane("sky").Acquire(ctx); err == nil {
		t.Error("the sky lane is free while a send to the sky runs")
	}
	d.Pass()
	<-d.Started()
	d.Pass()
	<-d.Started()
	d.Pass()
	for _, r := range []<-chan core.Result{a, b, c} {
		if res := <-r; res.Failed() {
			t.Errorf("%+v", res)
		}
	}
	sent := d.Sent()
	got := []uint32{}
	for _, s := range sent {
		got = append(got, s.Mask)
	}
	want := []string{"0x0081ACC", "screen", "0x008163E"}
	if len(sent) != 3 || !slices.Equal(sent[0].Pulses, skyPulses(t, want[0])) || sent[1].Mask != 2 ||
		!slices.Equal(sent[2].Pulses, skyPulses(t, want[2])) {
		t.Errorf("order: masks %v", got)
	}
	if d.MostActive() != 1 {
		t.Errorf("%d sends at one time on one emitter", d.MostActive())
	}
}

// Two MCE units are two consumers of the queue: two devices that both
// reach send at the same time. A device that only one unit reaches waits
// for that unit, while the other unit serves the sends behind it.
func TestTwoEmitters(t *testing.T) {
	const two = `{
	  "emitters": {"left": {"device": "/dev/lirc0"}, "right": {"device": "/dev/lirc1"}},
	  "devices": {
	    "a": {"protocol": "nec", "codes": {"k": "0x0101"}},
	    "b": {"protocol": "nec", "codes": {"k": "0x0202"}},
	    "c": {"emitters": {"left": []}, "protocol": "nec", "codes": {"k": "0x0303"}}
	  }
	}`
	l, r := lirctest.New("/dev/lirc0", lirctest.MCE()), lirctest.New("/dev/lirc1", lirctest.MCE())
	l.Gate()
	r.Gate()
	g := newRig(t, two, l, r)
	g.await("left", ir.Ready)
	g.await("right", ir.Ready)
	g.auto()
	a := g.async(ir.Send, "a", "k")
	<-l.Started()
	b := g.async(ir.Send, "b", "k")
	<-r.Started()
	// Both units send at once. c waits for the left unit.
	c := g.async(ir.Send, "c", "k")
	<-g.waits
	r.Pass()
	<-b
	l.Pass()
	<-a
	<-l.Started()
	l.Pass()
	<-c
	if n := len(l.Sent()); n != 2 {
		t.Errorf("left sent %d", n)
	}
	if n := len(r.Sent()); n != 1 {
		t.Errorf("right sent %d", n)
	}
	if l.MostActive() != 1 || r.MostActive() != 1 {
		t.Error("two sends at one time on one emitter")
	}
}

// When the device goes away while a send waits for it, the send fails.
func TestUnplugFailsTheWait(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	d.Gate()
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	a := g.async(ir.Send, "sky", "home", "1")
	<-d.Started()
	b := g.async(ir.Send, "screen", "down")
	<-g.waits
	d.Unplug()
	ra, rb := <-a, <-b
	if !ra.Failed() || ra.Stderr != ir.ErrGone.Error() {
		t.Errorf("a %+v", ra)
	}
	if !rb.Failed() || rb.Stderr != "the IR emitter mce (/dev/lirc0) is absent" {
		t.Errorf("b %+v", rb)
	}
}

// The gap after the last frame is a quiet time: two presses in a row
// do not merge into one, as the RC6 toggle bit stays 0.
func TestQuietBetweenPresses(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	if r := g.run(ir.Send, "sky", "home", "1"); r.Failed() {
		t.Fatalf("%+v", r)
	}
	before := g.h.TimersSet()
	res := g.async(ir.Send, "sky", "home", "1")
	g.advanceGap(before, 99*time.Millisecond)
	if n := len(d.Sent()); n != 1 {
		t.Errorf("%d frames within the quiet time", n)
	}
	g.h.Advance(time.Millisecond)
	if r := <-res; r.Failed() {
		t.Fatalf("%+v", r)
	}
	if n := len(d.Sent()); n != 2 {
		t.Errorf("%d frames", n)
	}
}

// Each send sets the mask and the duty cycle: the device keeps the last
// values. A device with no route goes out on all the emitter's ports;
// with no "ports", on all the ports that the device tells.
func TestMaskAndDutyEachSend(t *testing.T) {
	const cfg = `{
	  "emitters": {"mce": {"device": "/dev/lirc0", "ports": [1, 2]}, "usb": {"device": "/dev/lirc1"}},
	  "devices": {
	    "sky": {"emitters": {"mce": [1]}, "protocol": "nec", "duty": 30, "codes": {"k": "0x0101"}},
	    "all": {"emitters": {"mce": []}, "protocol": "nec", "codes": {"k": "0x0202"}},
	    "far": {"emitters": {"usb": []}, "protocol": "nec", "codes": {"k": "0x0303"}}
	  }
	}`
	can := lirctest.MCE()
	can.Duty = true
	m, u := lirctest.New("/dev/lirc0", can), lirctest.New("/dev/lirc1", can)
	g := newRig(t, cfg, m, u)
	g.await("mce", ir.Ready)
	g.await("usb", ir.Ready)
	g.auto()
	for _, dev := range []string{"sky", "all", "far"} {
		if r := g.run(ir.Send, dev, "k"); r.Failed() {
			t.Fatalf("%s: %+v", dev, r)
		}
	}
	ms := m.Sent()
	if len(ms) != 2 || ms[0].Mask != 1 || ms[0].Duty != 30 || ms[1].Mask != 3 || ms[1].Duty != ir.DefaultDuty {
		t.Errorf("mce %+v", ms)
	}
	if us := u.Sent(); len(us) != 1 || us[0].Mask != 3 || us[0].Duty != ir.DefaultDuty {
		t.Errorf("usb %+v", us)
	}
}

// A receiver that fails, but not as a gone device, leaves the emitter
// ready for sends, with one log line: no ready and gone in a loop.
func TestReceiveFails(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	d.FailReceive(errors.New("busy"))
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	if r := g.run(ir.Send, "screen", "down"); r.Failed() {
		t.Fatalf("%+v", r)
	}
	want := []string{"ir mce: /dev/lirc0 is ready",
		"ir mce: /dev/lirc0 cannot receive, so only a send tells when it goes: busy"}
	logs := g.h.Logs()
	for len(logs) < 2 {
		<-yield()
		logs = append(logs, g.h.Logs()...)
	}
	if !slices.Equal(logs, want) || d.Opens() != 1 {
		t.Errorf("logs %q, %d opens", logs, d.Opens())
	}
	// A gone device still shows: the send fails, and the emitter opens
	// the device again.
	d.Unplug()
	if r := g.run(ir.Send, "screen", "down"); !r.Failed() {
		t.Errorf("%+v", r)
	}
	g.await("mce", ir.Absent)
}

// After the stop, a send finds no emitter.
func TestSendAfterStop(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	g.h.Close()
	if r := g.run(ir.Send, "screen", "down"); r.Stderr != "the IR emitter mce (/dev/lirc0) is absent" {
		t.Errorf("%+v", r)
	}
}

// A device that cannot choose its ports sends on all; one log line
// tells it.
func TestNoPorts(t *testing.T) {
	d := lirctest.New("/dev/lirc0", ir.Can{Send: true, Carrier: true})
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	if r := g.run(ir.Send, "screen", "down"); r.Failed() {
		t.Fatalf("%+v", r)
	}
	if s := d.Sent(); len(s) != 1 || s[0].Mask != 0 {
		t.Errorf("%+v", s)
	}
	logs := g.h.Logs()
	if !slices.Contains(logs, "ir mce: /dev/lirc0 cannot choose its ports: it sends on all of them") {
		t.Errorf("logs %q", logs)
	}
}

// The source with no argument is the one emitter; a wrong name logs
// and shows absent.
func TestSourceArgs(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	g := newRig(t, room, d)
	g.await("mce", ir.Ready)
	got := make(chan state.State, 8)
	g.h.OnLoop(func() {
		g.h.Watch(core.SourceRef{Name: ir.Source}, func(st state.State) { got <- st })
		g.h.Watch(core.SourceRef{Name: ir.Source, Args: []string{"tv"}}, func(st state.State) { got <- st })
	})
	if st := <-got; st.Name != ir.Ready {
		t.Errorf("no argument: %+v", st)
	}
	if st := <-got; st.Name != ir.Absent {
		t.Errorf("tv: %+v", st)
	}
	if logs := g.h.Logs(); !slices.Contains(logs, `ir tv: no emitter "tv" in the "ir" section`) {
		t.Errorf("logs %q", logs)
	}
}

// `tally ir learn` prints the code of each press until ctx ends.
func TestLearn(t *testing.T) {
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	m := ir.New(ir.Options{Open: lirctest.NewBus(d).Open})
	ctx, cancel := context.WithCancel(context.Background())
	printed := make(chan string, 8)
	var logs []string
	done := make(chan error, 1)
	go func() {
		done <- m.(module.Commander).Command(ctx, []string{"learn"}, func(s string) { printed <- s },
			func(s string) { logs = append(logs, s) })
	}()
	for d.Receivers() == 0 {
		<-yield()
	}
	f := skyPulses(t, "0x0081A0C")
	var press []int
	for range 3 {
		for i, p := range f {
			if i%2 == 1 {
				press = append(press, -int(p))
			} else {
				press = append(press, int(p))
			}
		}
		press = append(press, -100000)
	}
	d.Play(press...)
	if s := <-printed; s != "rc6-6-28 0x0081A0C x3" {
		t.Errorf("printed %q", s)
	}
	d.Play(+100, -200, +300)
	if s := <-printed; s != "raw +100 -200 +300 x1" {
		t.Errorf("printed %q", s)
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if len(logs) != 1 || logs[0] != "listening on /dev/lirc0: press each key of the remote; Ctrl+C ends" {
		t.Errorf("logs %q", logs)
	}
}

func TestLearnErrors(t *testing.T) {
	d := lirctest.New("/dev/lirc0", ir.Can{Send: true})
	for _, c := range []struct {
		opts ir.Options
		args []string
		want string
	}{
		{ir.Options{}, []string{"learn"}, "ir learn: this system has no LIRC devices"},
		{ir.Options{Open: lirctest.NewBus().Open}, []string{"learn"}, "ir learn: open /dev/lirc0: no such file or directory"},
		{ir.Options{Open: lirctest.NewBus(d).Open}, []string{"learn"}, "ir learn: /dev/lirc0 cannot receive"},
		{ir.Options{}, []string{"send"}, "ir: the command is `tally ir learn [--device PATH]`"},
		{ir.Options{}, []string{"learn", "--device"}, "ir learn: the only option is --device PATH"},
		{ir.Options{Open: lirctest.NewBus().Open}, []string{"learn", "--device", "/dev/lirc1"}, "ir learn: open /dev/lirc1: no such file or directory"},
	} {
		err := ir.New(c.opts).(module.Commander).Command(context.Background(), c.args, func(string) {}, func(string) {})
		if err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %s", c.args, err, c.want)
		}
	}
}
