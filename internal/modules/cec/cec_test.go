package cec_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/cec/cectest"
	"github.com/danielbodart/tally/internal/state"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// The bus of the play room (docs/av-control.md).
var (
	projector = cectest.Device{Path: "0.0.0.0", Type: "tv", Power: "standby"}
	denon     = cectest.Device{Path: "1.0.0.0", Name: "AVR-X2300W", Type: "audio", Power: "standby"}
	sky       = cectest.Device{Path: "1.1.0.0", Name: "Sky", Type: "playback", Power: "on"}
	bluray    = cectest.Device{Path: "1.3.0.0", Name: "BD", Type: "playback", Power: "standby"}
	nswitch   = cectest.Device{Path: "1.4.0.0", Name: "NintendoSwitch", Type: "playback", Power: "on"}
)

var room = cec.Config{Setup: cec.Setup{Adapter: "auto", OSDName: "tally"}, Every: 10 * time.Second,
	Devices: []cec.Device{
		{ID: "projector", Path: "0.0.0.0", Absent: "warming"},
		{ID: "denon", Path: "1.0.0.0", Absent: "absent"},
		{ID: "sky", Path: "1.1.0.0", Absent: "absent"},
		{ID: "bluray", Path: "1.3.0.0", Absent: "absent"},
		{ID: "switch", Path: "1.4.0.0", Absent: "absent"},
	}}

// rig is the module on a modtest host, on a fake bus, with the states
// of the sources of each device.
type rig struct {
	t   *testing.T
	h   *modtest.Host
	bus *cectest.Bus
	mu  sync.Mutex
	now map[string]state.State
}

func newRig(t *testing.T, withDriver bool) *rig {
	t.Helper()
	g := &rig{t: t, h: modtest.New(t0), bus: cectest.New(), now: map[string]state.State{}}
	o := cec.Options{}
	if withDriver {
		o.Open = g.bus.Open
	}
	g.h.Mount(cec.New(o), room)
	for _, d := range room.Devices {
		for _, src := range []string{cec.PowerSource, cec.ActiveSource} {
			key := src + " " + d.ID
			g.h.OnLoop(func() {
				g.h.Watch(core.SourceRef{Name: src, Args: []string{d.ID}}, func(s state.State) {
					g.mu.Lock()
					defer g.mu.Unlock()
					g.now[key] = s
				})
			})
		}
	}
	t.Cleanup(g.h.Close)
	return g
}

// power gives the state name of "cec.power <id>".
func (g *rig) power(id string) string { return g.state(cec.PowerSource, id).Name }

func (g *rig) state(src, id string) state.State {
	g.t.Helper()
	g.h.Settle()
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.now[src+" "+id]
	if !ok {
		g.t.Fatalf("no state of %s %s", src, id)
	}
	return s
}

// powers gives the power of each device, in the order of the room.
func (g *rig) powers() string {
	var out []string
	for _, d := range room.Devices {
		out = append(out, d.ID+"="+g.power(d.ID))
	}
	return strings.Join(out, " ")
}

func (g *rig) run(name string, args ...string) core.Result {
	return g.h.Run(core.ActionRef{Name: name, Args: args})
}

// up places the room on the bus and brings the bus up: the first scan.
func (g *rig) up() {
	g.bus.Place(0, projector)
	g.bus.Place(5, denon)
	g.bus.Place(4, sky)
	g.bus.Place(8, bluray)
	g.bus.Up(1)
	g.h.Settle()
}

func TestNoDriverIsNone(t *testing.T) {
	g := newRig(t, false)
	if got := g.power("sky"); got != "none" {
		t.Errorf("power %q", got)
	}
	if got := g.state(cec.ActiveSource, "sky").Name; got != "none" {
		t.Errorf("active %q", got)
	}
	r := g.run(cec.Standby, "sky")
	if !r.Failed() || !r.Missing {
		t.Errorf("standby %+v", r)
	}
	if logs := g.h.Logs(); len(logs) != 0 {
		t.Errorf("logs %q", logs)
	}
}

// Until the bus is up and the first scan ended, each device is offline.
// The scan asks each logical address but tally's own for its path, then
// each one that took it for its power and its name.
func TestTheFirstScanFindsTheDevicesByPath(t *testing.T) {
	g := newRig(t, true)
	if got := g.power("sky"); got != "offline" {
		t.Errorf("before up: %q", got)
	}
	g.up()
	if want := "projector=standby denon=standby sky=on bluray=standby switch=absent"; g.powers() != want {
		t.Errorf("powers %s, want %s", g.powers(), want)
	}
	sent := g.bus.Sent()
	if want := scanOfTheRoom(); !slices.Equal(sent, want) {
		t.Errorf("sent %q\nwant %q", sent, want)
	}
	s := g.state(cec.PowerSource, "sky")
	for k, v := range map[string]string{"path": "1.1.0.0", "address": "4", "name": "Sky", "type": "playback", "active": "false"} {
		if got, _ := s.Get(k); got != v {
			t.Errorf("sky %s = %q, want %q", k, got, v)
		}
	}
	if s := g.state(cec.PowerSource, "projector"); !s.Equal(state.New("standby", "path", "0.0.0.0", "address", "0",
		"active", "false", "type", "tv")) {
		t.Errorf("projector %+v", s)
	}
}

// Logical addresses move: a device is found by its path. The Sky puck
// goes to deep standby and leaves address 4; the Switch wakes and
// claims 4; then the Sky puck wakes at 11.
func TestDevicesMoveLogicalAddresses(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Leave(4)
	g.h.Advance(10 * time.Second)
	if g.power("sky") != "absent" {
		t.Fatalf("sky after it left: %s", g.powers())
	}
	g.bus.Sent()
	g.bus.Wake(4, nswitch)
	if want := "projector=standby denon=standby sky=absent bluray=standby switch=on"; g.powers() != want {
		t.Errorf("after the switch woke: %s", g.powers())
	}
	if sent := g.bus.Sent(); !slices.Equal(sent, []string{"power? 4"}) {
		t.Errorf("sent %q", sent)
	}
	g.bus.Wake(11, sky)
	if want := "projector=standby denon=standby sky=on bluray=standby switch=on"; g.powers() != want {
		t.Errorf("after the sky woke: %s", g.powers())
	}
	if a, _ := g.state(cec.PowerSource, "sky").Get("address"); a != "b" {
		t.Errorf("sky address %q", a)
	}
	if a, _ := g.state(cec.PowerSource, "switch").Get("address"); a != "4" {
		t.Errorf("switch address %q", a)
	}
}

// The poll finds a change that no device told, and a device that left.
// The projector leaves the bus while it warms: its "absent" is
// "warming". The power transitions show as warming and cooling.
func TestThePollFollowsThePower(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	g.bus.SetPower(8, "on")
	g.bus.Leave(0)
	g.h.Advance(10 * time.Second)
	if want := "projector=warming denon=standby sky=on bluray=on switch=absent"; g.powers() != want {
		t.Errorf("powers %s, want %s", g.powers(), want)
	}
	// The poll asks the devices on the bus, and the last address of the
	// projector.
	if sent := g.bus.Sent(); !slices.Equal(sent, []string{"power? 0", "power? 4", "power? 5", "power? 8"}) {
		t.Errorf("sent %q", sent)
	}
	g.bus.Place(0, cectest.Device{Path: "0.0.0.0", Type: "tv", Power: "warming"})
	g.bus.SetPower(4, "cooling")
	g.h.Advance(10 * time.Second)
	if want := "projector=warming denon=standby sky=cooling bluray=on switch=absent"; g.powers() != want {
		t.Errorf("powers %s, want %s", g.powers(), want)
	}
	// The projector came back: a poll asks for its path again.
	if sent := g.bus.Sent(); !slices.Equal(sent, []string{"power? 4", "power? 5", "power? 8", "power? 0", "path? 0"}) {
		t.Errorf("sent %q", sent)
	}
	g.bus.SetPower(0, "on")
	g.h.Advance(10 * time.Second)
	if got := g.power("projector"); got != "on" {
		t.Errorf("projector %q", got)
	}
}

// A full scan runs again every minute: a device that told nothing when
// it woke shows then.
func TestTheRescanFindsASilentDevice(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Place(11, nswitch)
	for range 5 {
		g.h.Advance(10 * time.Second)
	}
	if g.power("switch") != "absent" {
		t.Fatalf("switch before the rescan: %s", g.powers())
	}
	g.h.Advance(10 * time.Second)
	if g.power("switch") != "on" {
		t.Errorf("switch after the rescan: %s", g.powers())
	}
}

// A refresh of a source polls its device at once.
func TestARefreshPollsTheDevice(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	g.bus.SetPower(4, "standby")
	done := make(chan struct{})
	g.h.OnLoop(func() {
		g.h.RefreshSource(core.SourceRef{Name: cec.PowerSource, Args: []string{"sky"}}, func() { close(done) })
	})
	<-done
	if got := g.power("sky"); got != "standby" {
		t.Errorf("sky %q", got)
	}
	if sent := g.bus.Sent(); !slices.Equal(sent, []string{"power? 4"}) {
		t.Errorf("sent %q", sent)
	}
}

// The active source follows Active Source, Routing Change and Inactive
// Source. A device that goes to standby is not the active source.
func TestTheActiveSource(t *testing.T) {
	g := newRig(t, true)
	g.up()
	active := func(id string) string { return g.state(cec.ActiveSource, id).Name }
	g.bus.Tell(cec.Report{Kind: cec.ActiveReport, From: 4, Path: "1.1.0.0"})
	if active("sky") != "active" || active("bluray") != "inactive" {
		t.Errorf("sky %s, bluray %s", active("sky"), active("bluray"))
	}
	if a, _ := g.state(cec.PowerSource, "sky").Get("active"); a != "true" {
		t.Errorf("the field active of sky: %q", a)
	}
	g.bus.Tell(cec.Report{Kind: cec.ActiveReport, From: 5, Path: "1.3.0.0"})
	if active("sky") != "inactive" || active("bluray") != "active" {
		t.Errorf("sky %s, bluray %s", active("sky"), active("bluray"))
	}
	g.bus.Tell(cec.Report{Kind: cec.InactiveReport, From: 8, Path: "1.3.0.0"})
	if active("bluray") != "inactive" {
		t.Errorf("bluray %s", active("bluray"))
	}
	g.bus.Tell(cec.Report{Kind: cec.ActiveReport, From: 4, Path: "1.1.0.0"})
	g.bus.Tell(cec.Report{Kind: cec.PowerReport, From: 4, Power: "standby"})
	if active("sky") != "inactive" {
		t.Errorf("sky in standby: %s", active("sky"))
	}
}

func TestTheActions(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	for _, c := range []struct {
		name string
		args []string
		sent string
	}{
		{cec.Standby, []string{"sky"}, "standby 4"},
		{cec.Standby, []string{"projector"}, "standby 0"},
		{cec.On, []string{"projector"}, "image-view-on 0"},
		{cec.On, []string{"bluray"}, "key 8 power-on"},
		{cec.Key, []string{"bluray", "play"}, "key 8 play"},
		{cec.StandbyAll, nil, "standby 15"},
		{cec.Raw, []string{"1f:36"}, "raw 1f:36"},
	} {
		if r := g.run(c.name, c.args...); r.Failed() {
			t.Errorf("%s %v: %+v", c.name, c.args, r)
		}
		// The action then asks for the power, until the device says it.
		if sent := g.bus.Sent(); len(sent) == 0 || sent[0] != c.sent || slices.ContainsFunc(sent[1:], func(s string) bool { return !strings.HasPrefix(s, "power? ") }) {
			t.Errorf("%s %v: sent %q, want %q", c.name, c.args, sent, c.sent)
		}
	}
	for _, c := range []struct {
		name string
		args []string
		err  string
	}{
		{cec.Standby, []string{"switch"}, "switch (1.4.0.0) is not on the CEC bus"},
		{cec.Standby, []string{"tv"}, `no device "tv" in the "cec" section`},
		{cec.Standby, nil, "takes 1 argument(s)"},
		{cec.Key, []string{"sky"}, "takes 2 argument(s)"},
		{cec.Raw, nil, "takes one argument"},
		{cec.StandbyAll, []string{"x"}, "takes no argument"},
	} {
		r := g.run(c.name, c.args...)
		if !r.Failed() || !strings.Contains(r.Stderr, c.err) {
			t.Errorf("%s %v: %+v, want %q", c.name, c.args, r, c.err)
		}
	}
	// A device that left since the last poll takes nothing.
	g.bus.Leave(8)
	if r := g.run(cec.Standby, "bluray"); !strings.Contains(r.Stderr, "bluray did not take the message") {
		t.Errorf("bluray: %+v", r)
	}
}

// The HDMI link drops for about 3 s when the Denon turns on. An action
// that finds the adapter offline waits for it, then sends.
func TestAnActionWaitsForTheLink(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Down("/dev/cec0 lost its HDMI link")
	g.bus.Sent()
	res := make(chan core.Result, 2)
	g.h.Do(core.ActionRef{Name: cec.On, Args: []string{"projector"}}, func(r core.Result) { res <- r })
	g.h.Do(core.ActionRef{Name: cec.On, Args: []string{"bluray"}}, func(r core.Result) { res <- r })
	g.h.Settle()
	g.h.Advance(3 * time.Second)
	if sent := g.bus.Sent(); len(sent) != 0 {
		t.Errorf("sent while down: %q", sent)
	}
	select {
	case r := <-res:
		t.Fatalf("ended while down: %+v", r)
	default:
	}
	// The link comes back: the scan runs, then the commands go out.
	g.bus.Up(1)
	for range 2 {
		if r := advanceUntil(g, res); r.Failed() {
			t.Errorf("%+v", r)
		}
	}
	g.h.Settle()
	var cmds []string
	for _, s := range g.bus.Sent() {
		if !strings.Contains(s, "?") {
			cmds = append(cmds, s)
		}
	}
	if !slices.Contains(cmds, "image-view-on 0") || !slices.Contains(cmds, "key 8 power-on") || len(cmds) != 2 {
		t.Errorf("sent %q", cmds)
	}
}

// A link that does not come back in LinkWait fails the action.
func TestAnActionWaitsForTheLinkOnlySoLong(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Down("gone")
	res := make(chan core.Result, 2)
	g.h.Do(core.ActionRef{Name: cec.Standby, Args: []string{"sky"}}, func(r core.Result) { res <- r })
	g.h.Do(core.ActionRef{Name: cec.StandbyAll}, func(r core.Result) { res <- r })
	g.h.Settle()
	g.h.Advance(cec.LinkWait - time.Second)
	select {
	case r := <-res:
		t.Fatalf("ended before the time: %+v", r)
	default:
	}
	g.h.Advance(time.Second)
	for range 2 {
		if r := <-res; !strings.Contains(r.Stderr, "the CEC adapter is offline: it did not come back in 15s") {
			t.Errorf("%+v", r)
		}
	}
}

// The source "cec.adapter" tells if the adapter is ready.
func TestTheAdapterSource(t *testing.T) {
	g := newRig(t, true)
	var mu sync.Mutex
	var got []string
	g.h.OnLoop(func() {
		g.h.Watch(core.SourceRef{Name: cec.AdapterSource}, func(s state.State) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, s.Name+" "+s.Values["adapter"])
		})
	})
	g.up()
	g.bus.Down("gone")
	g.h.Settle()
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"offline ", "ready /dev/cec0", "offline "}; !slices.Equal(got, want) {
		t.Errorf("states %q, want %q", got, want)
	}
}

// A command to a device takes the device lane, then the adapter lane.
// While another module holds the Sky's device lane, the command to the
// Sky waits, but the poll still runs: it takes only the adapter lane.
func TestTheLanes(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	release, err := g.h.DeviceLane("sky").Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res := make(chan core.Result, 1)
	// The command waits for the device lane: that counts as parked.
	g.h.Do(core.ActionRef{Name: cec.Standby, Args: []string{"sky"}}, func(r core.Result) { res <- r })
	g.h.Advance(10 * time.Second)
	if sent := g.bus.Sent(); slices.Contains(sent, "standby 4") || !slices.Contains(sent, "power? 4") {
		t.Errorf("sent while the lane is held: %q", sent)
	}
	release()
	if r := <-res; r.Failed() {
		t.Errorf("standby %+v", r)
	}
	if sent := g.bus.Sent(); !slices.Equal(sent, []string{"standby 4", "power? 4"}) {
		t.Errorf("sent %q", sent)
	}
}

// cec.on ends when the device itself says on, not when the message
// went out. It tells each state that it sees on the way. A key and a
// raw frame cannot check: they say so.
func TestOnWaitsUntilTheDeviceSaysOn(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Stubborn(true)
	g.bus.SetPower(0, "standby")
	var mu sync.Mutex
	var notes []string
	res := make(chan core.Result, 1)
	g.h.DoNoted(core.ActionRef{Name: cec.On, Args: []string{"projector"}}, func(st core.StepStatus, d string) {
		mu.Lock()
		notes = append(notes, strconv.Itoa(int(st))+":"+d)
		mu.Unlock()
	}, func(r core.Result) { res <- r })
	seen := func(note string) bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(notes, note)
	}
	// The clock moves a poll at a time until the action saw each state.
	g.h.Settle()
	for !seen("6:standby") {
		g.h.Advance(cec.ConfirmEvery)
	}
	g.bus.SetPower(0, "warming")
	for !seen("6:warming") {
		g.h.Advance(cec.ConfirmEvery)
	}
	g.bus.SetPower(0, "on")
	r := advanceUntil(g, res)
	if r.Failed() || r.Unchecked {
		t.Fatalf("%+v", r)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"5:", "6:standby", "6:warming"}
	if !slices.Equal(notes, want) {
		t.Errorf("notes %q, want %q", notes, want)
	}
	if r := g.run(cec.Key, "bluray", "play"); r.Failed() || !r.Unchecked {
		t.Errorf("key %+v", r)
	}
}

// advanceUntil moves the clock a poll at a time until the action ends.
// A move can come before the action waits for its next poll, so the
// test does not count the moves.
func advanceUntil(g *rig, res <-chan core.Result) core.Result {
	for {
		select {
		case r := <-res:
			return r
		default:
			g.h.Advance(cec.ConfirmEvery)
		}
	}
}

// The projector came on by an earlier press, and it is not on the bus
// while it warms up. A second cec.on waits for it. For a device that is
// off when it is not on the bus, cec.on fails at once.
func TestOnWaitsForADeviceThatWarmsUpOffTheBus(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Leave(0)
	res := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: cec.On, Args: []string{"projector"}}, func(r core.Result) { res <- r })
	g.h.Settle()
	for range 5 {
		g.h.Advance(cec.ConfirmEvery)
	}
	select {
	case r := <-res:
		t.Fatalf("ended while it warms up: %+v", r)
	default:
	}
	g.bus.Place(0, cectest.Device{Path: "0.0.0.0", Power: "on"})
	if r := advanceUntil(g, res); r.Failed() {
		t.Errorf("%+v", r)
	}
	if r := g.run(cec.On, "switch"); !r.Failed() || !strings.Contains(r.Stderr, "is not on the CEC bus") {
		t.Errorf("the switch: %+v", r)
	}
}

// A device that does not turn on fails cec.on after ConfirmOnFor, with
// the state that it kept.
func TestOnFailsWhenTheDeviceStaysOff(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Stubborn(true)
	g.bus.SetPower(8, "standby")
	res := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: cec.On, Args: []string{"bluray"}}, func(r core.Result) { res <- r })
	g.h.Settle()
	start := g.h.FakeClock().Now()
	r := advanceUntil(g, res)
	if took := g.h.FakeClock().Now().Sub(start); took < cec.ConfirmOnFor {
		t.Errorf("failed after %v", took)
	}
	if !r.Failed() || !strings.Contains(r.Stderr, "bluray is still standby after 2m0s") {
		t.Errorf("%+v", r)
	}
}

// Two commands to one device are in order. A command to another device
// waits for the adapter lane.
func TestCommandsTakeTurnsOnTheBus(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	free := g.bus.Hold(g.h.Park)
	res := make(chan core.Result, 3)
	g.h.Do(core.ActionRef{Name: cec.Key, Args: []string{"sky", "play"}}, func(r core.Result) { res <- r })
	// The first command holds the bus. The two others wait for a lane.
	g.h.Settle()
	g.h.Do(core.ActionRef{Name: cec.Key, Args: []string{"sky", "pause"}}, func(r core.Result) { res <- r })
	g.h.Do(core.ActionRef{Name: cec.Key, Args: []string{"bluray", "stop"}}, func(r core.Result) { res <- r })
	free()
	for range 3 {
		if r := <-res; r.Failed() {
			t.Errorf("%+v", r)
		}
	}
	g.h.Settle()
	sent := g.bus.Sent()
	if len(sent) != 3 || sent[0] != "key 4 play" || slices.Index(sent, "key 4 pause") < 1 || !slices.Contains(sent, "key 8 stop") {
		t.Errorf("sent %q", sent)
	}
}

// A bus that goes down is offline; when it comes up again, a new scan
// runs. A failure of the bus logs once.
func TestDownAndUp(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Down("/dev/cec0 lost its HDMI link")
	if got := g.power("sky"); got != "offline" {
		t.Errorf("down: %q", got)
	}
	g.bus.Sent()
	g.h.Advance(10 * time.Second)
	if sent := g.bus.Sent(); len(sent) != 0 {
		t.Errorf("sent while down: %q", sent)
	}
	g.bus.Up(2)
	if want := "projector=standby denon=standby sky=on bluray=standby switch=absent"; g.powers() != want {
		t.Errorf("powers %s", g.powers())
	}
	if sent := g.bus.Sent(); slices.Contains(sent, "path? 2") || !slices.Contains(sent, "path? 1") {
		t.Errorf("the scan asked its own address: %q", sent)
	}
	g.bus.Fail("transmit 10:8f: arbitration lost")
	g.h.Advance(10 * time.Second)
	g.h.Advance(10 * time.Second)
	if logs := g.h.Logs(); !slices.Equal(logs, []string{"cec: transmit 10:8f: arbitration lost"}) {
		t.Errorf("logs %q", logs)
	}
	g.bus.Fail("")
	if g.power("sky") != "on" {
		t.Errorf("a failed poll changed the power: %s", g.powers())
	}
}

func TestTheModuleClosesTheBus(t *testing.T) {
	h := modtest.New(t0)
	bus := cectest.New()
	h.Mount(cec.New(cec.Options{Open: bus.Open}), room)
	if got := bus.Setup(); got != room.Setup {
		t.Errorf("setup %+v", got)
	}
	h.Close()
	if !bus.Closed() {
		t.Error("the bus is open")
	}
}

func parse(t *testing.T, text string) (any, error) {
	t.Helper()
	v, err := jsonx.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return cec.New(cec.Options{}).Section().Check(v.(*jsonx.Object), module.CheckEnv{})
}

func TestTheSection(t *testing.T) {
	got, err := parse(t, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if c := got.(cec.Config); c.Adapter != "auto" || c.OSDName != "tally" || c.Every != 10*time.Second || len(c.Devices) != 0 {
		t.Errorf("defaults %+v", c)
	}
	got, err = parse(t, `{"adapter": "/dev/cec0", "osdName": "deck", "every": "5s",
		"devices": {"projector": {"path": "0.0.0.0", "absent": "warming"}, "sky": {"path": "1.1.0.0"}, "x": {"path": "1.A.0.0"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := cec.Config{Setup: cec.Setup{Adapter: "/dev/cec0", OSDName: "deck"}, Every: 5 * time.Second, Devices: []cec.Device{
		{ID: "projector", Path: "0.0.0.0", Absent: "warming"}, {ID: "sky", Path: "1.1.0.0", Absent: "absent"},
		{ID: "x", Path: "1.a.0.0", Absent: "absent"}}}
	if c := got.(cec.Config); c.Setup != want.Setup || c.Every != want.Every || !slices.Equal(c.Devices, want.Devices) {
		t.Errorf("config %+v", c)
	}
	args := cec.New(cec.Options{}).Section().Args(got)
	if !slices.Equal(args[cec.PowerSource], []string{"projector", "sky", "x"}) {
		t.Errorf("args %v", args)
	}
	for text, msg := range map[string]string{
		`{"adapter": "cec0"}`:                                                 `config.cec.adapter: must be "auto" or the path`,
		`{"osdName": "a name that is too long"}`:                              "config.cec.osdName: must be 1 to 14 ASCII characters",
		`{"every": "100ms"}`:                                                  "config.cec.every: must be a time of 1s or more",
		`{"devices": []}`:                                                     "config.cec.devices: must be an object",
		`{"devices": {"sky": {"path": "1.1.0"}}}`:                             "config.cec.devices.sky.path: must be an HDMI path",
		`{"devices": {"sky": {}}}`:                                            "config.cec.devices.sky.path: must be a string",
		`{"devices": {"a b": {"path": "1.1.0.0"}}}`:                           "config.cec.devices.a b: must be letters",
		`{"devices": {"sky": {"path": "1.1.0.0", "absent": "x"}}}`:            "config.cec.devices.sky.absent: must be one of",
		`{"devices": {"sky": {"path": "1.1.0.0"}, "s": {"path": "1.1.0.0"}}}`: `config.cec.devices.s.path: is the path of "sky" too`,
		`{"devices": {"sky": {"path": "1.1.0.0", "name": "Sky"}}}`:            "config.cec.devices.sky.name: unknown field",
		`{"bus": 1}`: "config.cec.bus: unknown field",
	} {
		if _, err := parse(t, text); err == nil || !strings.HasPrefix(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", text, err, msg)
		}
	}
}

// A scan of an older bus stops: after the bus went down and up while a
// poll waited for the bus, the poll sends nothing more, and the new scan
// runs as a whole.
func TestAPollOfAnOlderBusStops(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	free := g.bus.Hold(g.h.Park)
	g.h.Advance(10 * time.Second) // the poll waits in "power? 0"
	g.bus.Down("gone")
	g.h.Settle()
	// The new scan waits for the adapter lane: count it as parked.
	unpark := g.h.Park()
	g.bus.Up(1)
	g.h.Settle()
	free()
	unpark()
	g.h.Settle()
	sent := g.bus.Sent()
	if len(sent) == 0 || sent[0] != "power? 0" {
		t.Fatalf("sent %q", sent)
	}
	// The answer of the old poll comes on the new bus: tally asks who
	// sent it, at a time that the scan does not fix. Apart from that
	// question, the new scan runs, and the old poll sends no more.
	rest, ok := sent[1:], false
	for i, l := range rest {
		if l == "path? 0" && slices.Equal(slices.Delete(slices.Clone(rest), i, i+1), scanOfTheRoom()) {
			ok = true
		}
	}
	if !ok {
		t.Errorf("after the old poll: %q\nwant %q and one more \"path? 0\"", rest, scanOfTheRoom())
	}
	if want := "projector=standby denon=standby sky=on bluray=standby switch=absent"; g.powers() != want {
		t.Errorf("powers %s", g.powers())
	}
	// The ticks go on.
	g.h.Advance(10 * time.Second)
	if sent := g.bus.Sent(); !slices.Equal(sent, []string{"power? 0", "power? 4", "power? 5", "power? 8"}) {
		t.Errorf("the next poll: %q", sent)
	}
}

// scanOfTheRoom is what the first scan of the room sends, with tally at
// logical address 1.
func scanOfTheRoom() []string {
	want := []string{"path? 0", "power? 0", "name? 0"}
	for la := 2; la < 15; la++ {
		l := strconv.Itoa(la)
		want = append(want, "path? "+l)
		if la == 4 || la == 5 || la == 8 {
			want = append(want, "power? "+l, "name? "+l)
		}
	}
	return want
}

// The answers to the power polls of a scan come after the scan on a
// real bus. Until they came, the first scan does not end: no device
// shows "absent" for a moment.
func TestTheFirstScanWaitsForTheAnswers(t *testing.T) {
	g := newRig(t, true)
	g.bus.Late(true)
	g.up()
	if want := "projector=offline denon=offline sky=offline bluray=offline switch=offline"; g.powers() != want {
		t.Errorf("before the answers: %s", g.powers())
	}
	g.bus.Flush()
	if want := "projector=standby denon=standby sky=on bluray=standby switch=absent"; g.powers() != want {
		t.Errorf("after the answers: %s", g.powers())
	}
	// A device that wakes shows when its answer comes, not "absent" and
	// then "on".
	var seen []string
	g.h.OnLoop(func() {
		g.h.Watch(core.SourceRef{Name: cec.PowerSource, Args: []string{"switch"}}, func(s state.State) { seen = append(seen, s.Name) })
	})
	g.bus.Wake(11, nswitch)
	g.h.Settle()
	g.bus.Flush()
	g.h.Settle()
	var got []string
	g.h.OnLoop(func() { got = seen })
	if !slices.Equal(got, []string{"absent", "on"}) {
		t.Errorf("the switch: %q", got)
	}
}

// When a device of the scan never answers, the first scan ends at the
// next tick.
func TestTheFirstScanEndsAtTheNextTick(t *testing.T) {
	g := newRig(t, true)
	g.bus.Late(true)
	g.up()
	g.bus.Late(false)
	g.h.Advance(10 * time.Second)
	if want := "projector=standby denon=standby sky=on bluray=standby switch=absent"; g.powers() != want {
		t.Errorf("powers %s", g.powers())
	}
}

// The link drops during a send: the action waits for it and sends
// again.
func TestASendThatLosesTheLinkSendsAgain(t *testing.T) {
	g := newRig(t, true)
	g.up()
	g.bus.Sent()
	free := g.bus.Hold(g.h.Park)
	res := make(chan core.Result, 1)
	g.h.Do(core.ActionRef{Name: cec.On, Args: []string{"projector"}}, func(r core.Result) { res <- r })
	g.h.Settle()
	// The hold must catch the action's message. A poll of the scanner
	// can take the adapter first: it then holds the adapter lane, and
	// the action waits for the lane (parked). Let the poll go, and hold
	// again.
	for !g.bus.Holding("image-view-on 0") {
		free()
		free = g.bus.Hold(g.h.Park)
		g.h.Settle()
	}
	g.bus.Down("/dev/cec0 lost its HDMI link")
	free()
	g.h.Settle()
	select {
	case r := <-res:
		t.Fatalf("ended while down: %+v", r)
	default:
	}
	g.bus.Up(1)
	// cec.on then polls the power until the projector says on: the
	// clock moves for the polls.
	if r := advanceUntil(g, res); r.Failed() {
		t.Errorf("%+v", r)
	}
	g.h.Settle()
	n := 0
	sent := g.bus.Sent()
	for _, s := range sent {
		if s == "image-view-on 0" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("sent image-view-on %d times, want 2: %q", n, sent)
	}
}
