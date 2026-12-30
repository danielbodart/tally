package sim

import (
	"bufio"
	"context"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	driverir "github.com/danielbodart/tally/driver/ir"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/testkit"
)

func TestMain(m *testing.M) { os.Exit(testkit.Main(m)) }

// rig is a room on a fake clock, with its bus open.
type rig struct {
	t    *testing.T
	clk  *clock.Fake
	room *Room
	bus  cec.Bus

	mu      sync.Mutex
	logs    []string
	reports []cec.Report
	pushes  []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	g := &rig{t: t, clk: clock.NewFake(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))}
	// The room has no work of its own after a timer: it acts in the
	// timer's function.
	clk := testkit.SettledClock{Fake: g.clk, Settle: func() {}}
	g.room = New(Options{Clock: clk, Timings: testTimings(), Log: func(s string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.logs = append(g.logs, s)
	}})
	g.room.push = func(lines []string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.pushes = append(g.pushes, lines...)
	}
	g.bus = g.room.openBus(cec.Setup{}, nil, func(r cec.Report) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.reports = append(g.reports, r)
	})
	g.advance(0)
	if got := g.takeReports(); len(got) != 1 || got[0].Kind != cec.Up {
		t.Fatalf("open: reports %v, want Up", got)
	}
	g.takeLogs()
	return g
}

func (g *rig) advance(d time.Duration) { g.clk.Advance(d) }

func (g *rig) takeLogs() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.logs
	g.logs = nil
	return out
}

func (g *rig) takeReports() []cec.Report {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.reports
	g.reports = nil
	return out
}

func (g *rig) takePushes() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.pushes
	g.pushes = nil
	return out
}

// send sends a command on the bus and gives the ack.
func (g *rig) send(c cec.Command) bool {
	g.t.Helper()
	ok, err := g.bus.Send(context.Background(), c)
	if err != nil {
		g.t.Fatalf("send %v: %v", c, err)
	}
	return ok
}

// power asks the power of a logical address: "" when no device takes
// it.
func (g *rig) power(la int) string {
	g.t.Helper()
	g.takeReports()
	if !g.send(cec.Command{Op: cec.AskPower, To: la}) {
		return ""
	}
	r := g.takeReports()
	if len(r) != 1 || r[0].Kind != cec.PowerReport {
		g.t.Fatalf("power? %d: reports %v", la, r)
	}
	return r[0].Power
}

// press sends one press of a Sky code: frames 100 ms apart, as the IR
// module does.
func (g *rig) press(value string, frames int) {
	g.t.Helper()
	c, err := driverir.ParseCode("rc6-6-28", value)
	if err != nil {
		g.t.Fatal(err)
	}
	p, err := c.Frame()
	if err != nil {
		g.t.Fatal(err)
	}
	dev, err := g.room.openIR("/dev/lirc0")
	if err != nil {
		g.t.Fatal(err)
	}
	for i := range frames {
		if i > 0 {
			g.advance(driverir.Duration(p) + 100*time.Millisecond)
		}
		if err := dev.Send(p); err != nil {
			g.t.Fatal(err)
		}
	}
}

func (g *rig) wantLogs(want ...string) {
	g.t.Helper()
	if got := g.takeLogs(); !slices.Equal(got, want) {
		g.t.Errorf("logs\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestProjectorWarmsUpOffTheBus(t *testing.T) {
	g := newRig(t)
	if got := g.power(0); got != "standby" {
		t.Fatalf("power %q, want standby", got)
	}
	g.send(cec.Command{Op: cec.SendImageViewOn, To: 0})
	g.wantLogs("room: cec <- image-view-on projector", "room: projector: warms up (leaves the bus)")
	g.advance(19 * time.Second)
	if got := g.power(0); got != "" {
		t.Fatalf("power %q while it warms up, want no answer", got)
	}
	g.advance(time.Second)
	g.wantLogs("room: projector: joins the bus at logical address 0", "room: projector: on")
	if got := g.takeReports(); len(got) != 1 || got[0].Kind != cec.PathReport || got[0].Path != "0.0.0.0" {
		t.Errorf("reports %v, want the path of the projector", got)
	}
	if got := g.power(0); got != "on" {
		t.Fatalf("power %q, want on", got)
	}
	g.send(cec.Command{Op: cec.SendStandby, To: 0})
	if got := g.power(0); got != "cooling" {
		t.Fatalf("power %q, want cooling", got)
	}
	g.advance(5 * time.Second)
	if got := g.power(0); got != "standby" {
		t.Fatalf("power %q, want standby", got)
	}
	g.wantLogs("room: cec <- standby projector", "room: projector: cools down", "room: projector: standby")
}

func TestSkyWakesWithIRPower(t *testing.T) {
	g := newRig(t)
	if got := g.power(4); got != "" {
		t.Fatalf("sky at 4: %q, want not on the bus", got)
	}
	g.send(cec.Command{Op: cec.SendKey, To: 4, Key: "power-on"})
	g.press("0x0081A0C", 5)
	g.wantLogs("room: cec <- key power-on to logical address 4: no device takes it", "room: ir <- sky power", "room: sky: wakes up")
	g.advance(5 * time.Second)
	g.wantLogs("room: sky: joins the bus at logical address 4")
	if got := g.takeReports(); len(got) != 1 || got[0].Kind != cec.PathReport || got[0].From != 4 {
		t.Errorf("reports %v, want the path of the sky at 4", got)
	}
	if got := g.power(4); got != "standby" {
		t.Fatalf("power %q, want standby while it wakes up", got)
	}
	g.advance(10 * time.Second)
	g.wantLogs("room: sky: on")
	if got := g.takeReports(); len(got) != 1 || got[0].Kind != cec.ActiveReport || got[0].Path != "1.1.0.0" {
		t.Errorf("reports %v, want the sky as the active source", got)
	}
	// Sky ignores the CEC keys, also the power-on key.
	g.send(cec.Command{Op: cec.SendKey, To: 4, Key: "play"})
	g.press("0x0081658", 3)
	g.wantLogs("room: cec <- key sky play", "room: sky: ignores the CEC key play", "room: ir <- sky up", "room: sky: up")
}

func TestSkyPowerIsAToggle(t *testing.T) {
	g := newRig(t)
	g.press("0x0081A0C", 5)
	g.advance(15 * time.Second)
	g.takeLogs()
	g.press("0x0081A0C", 5)
	g.wantLogs("room: ir <- sky power", "room: sky: light standby (stays on the bus)")
	// The frames of one press come 100 ms apart; the next press comes
	// later, else it is the same press, as a held key.
	g.advance(time.Second)
	g.press("0x0081A0C", 5)
	g.wantLogs("room: ir <- sky power", "room: sky: wakes up")
	g.advance(time.Second)
	g.press("0x0081A0C", 5)
	g.wantLogs("room: ir <- sky power", "room: sky: ignores power (it wakes up)")
	// From light standby, the puck is on the bus already: it does not
	// join again.
	g.advance(12 * time.Second)
	g.wantLogs()
	g.advance(time.Second)
	g.wantLogs("room: sky: on")
}

func TestSkyLightThenDeepStandby(t *testing.T) {
	g := newRig(t)
	g.press("0x0081A0C", 5)
	g.advance(15 * time.Second)
	g.takeLogs()
	g.send(cec.Command{Op: cec.SendStandby, To: 4})
	g.wantLogs("room: cec <- standby sky", "room: sky: light standby (stays on the bus)")
	g.advance(59 * time.Second)
	if got := g.power(4); got != "standby" {
		t.Fatalf("power %q, want standby on the bus", got)
	}
	g.advance(time.Second)
	g.wantLogs("room: sky: deep standby (leaves the bus)")
	if got := g.power(4); got != "" {
		t.Fatalf("power %q, want not on the bus", got)
	}
}

func TestSourcesObeyCEC(t *testing.T) {
	g := newRig(t)
	g.send(cec.Command{Op: cec.SendKey, To: 8, Key: "play"})
	g.send(cec.Command{Op: cec.SendKey, To: 8, Key: "power-on"})
	if got := g.power(8); got != "warming" {
		t.Fatalf("power %q, want warming", got)
	}
	g.advance(2 * time.Second)
	g.send(cec.Command{Op: cec.SendKey, To: 8, Key: "select"})
	g.wantLogs("room: cec <- key bluray play", "room: bluray: ignores play (standby)",
		"room: cec <- key bluray power-on", "room: bluray: warms up", "room: bluray: on",
		"room: cec <- key bluray select", "room: bluray: select")
	g.send(cec.Command{Op: cec.SendStandby, To: 15})
	g.advance(time.Second)
	if got := g.power(8); got != "standby" {
		t.Fatalf("power %q, want standby", got)
	}
	g.wantLogs("room: cec <- standby all", "room: bluray: standby")
}

// The Switch OLED sleeps off the bus, as the real one does in its dock:
// CEC cannot reach it. Only its own power button wakes it. It then joins
// the bus and claims the active source. A Standby puts it to sleep, off
// the bus again.
func TestSwitchSleepsOffTheBus(t *testing.T) {
	g := newRig(t)
	if got := g.room.Control("status"); !strings.Contains(got, "switch: asleep, not on the bus") {
		t.Fatalf("status at the start:\n%s", got)
	}
	if g.send(cec.Command{Op: cec.SendKey, To: 11, Key: "power-on"}) {
		t.Error("the power-on key took: want no device at 11")
	}
	g.advance(30 * time.Second)
	g.wantLogs("room: cec <- key power-on to logical address 11: no device takes it")
	if got := g.takeReports(); len(got) != 0 {
		t.Errorf("reports %v, want none", got)
	}
	// Sky takes 4, so the Switch at its wake takes its own 11.
	g.room.Control("switch on")
	g.advance(2 * time.Second)
	g.wantLogs("room: switch: its power button wakes it", "room: switch: joins the bus at logical address 11",
		"room: switch: warms up", "room: switch: on")
	got := g.takeReports()
	if len(got) != 2 || got[0].Kind != cec.PathReport || got[1].Kind != cec.ActiveReport {
		t.Errorf("reports %v, want its path, then the active source", got)
	}
	g.send(cec.Command{Op: cec.SendStandby, To: 11})
	g.advance(time.Second)
	g.wantLogs("room: cec <- standby switch", "room: switch: sleeps (leaves the bus)")
	if got := g.room.Control("status"); !strings.Contains(got, "switch: asleep, not on the bus") {
		t.Errorf("status after Standby:\n%s", got)
	}
}

// The sim answers SSFUN and SSSOD as Dan's receiver did on 30 December
// 2026 (docs/av-control.md, "Telnet findings").
func TestDenonInputLists(t *testing.T) {
	g := newRig(t)
	fun := []string{"SSFUNDVD Playstation", "SSFUNBD Blu-ray", "SSFUNTV TV Audio", "SSFUNSAT/CBL Sky",
		"SSFUNMPLAY Google TV", "SSFUNGAME Switch", "SSFUNAUX1 AUX1", "SSFUNCD CD", "SSFUNAUX2 PC"}
	if got := g.room.denonLine("SSFUN ?"); !slices.Equal(got, fun) {
		t.Errorf("SSFUN ?: %q", got)
	}
	sod := []string{"SSSODDVD USE", "SSSODBD USE", "SSSODTV USE", "SSSODSAT/CBL USE", "SSSODMPLAY USE", "SSSODBT USE",
		"SSSODGAME USE", "SSSODAUX1 USE", "SSSODCD DEL", "SSSODAUX2 USE", "SSSODTUNER USE", "SSSODUSB/IPOD DEL",
		"SSSODFAVORITES DEL", "SSSODIRADIO USE", "SSSODSIRIUSXM DEL", "SSSODSERVER USE"}
	if got := g.room.denonLine("SSSOD ?"); !slices.Equal(got, sod) {
		t.Errorf("SSSOD ?: %q", got)
	}
}

func TestDenonIgnoresCommandsJustAfterOn(t *testing.T) {
	g := newRig(t)
	if got := g.room.denonLine("MV30"); got != nil {
		t.Errorf("MV30 in standby: %v, want no reply", got)
	}
	if got := g.room.denonLine("PWON"); got != nil {
		t.Errorf("PWON: reply %v, want a push", got)
	}
	if got := g.takePushes(); !slices.Equal(got, []string{"ZMON", "PWON"}) {
		t.Errorf("pushes %v", got)
	}
	// The HDMI link of the Pi drops.
	if got := g.takeReports(); len(got) != 1 || got[0].Kind != cec.Down {
		t.Errorf("reports %v, want Down", got)
	}
	if _, err := g.bus.Send(context.Background(), cec.Command{Op: cec.AskPower, To: 0}); err == nil {
		t.Error("send with no link: no error")
	}
	g.advance(time.Second)
	if got := g.room.denonLine("SIBD"); got != nil {
		t.Errorf("SIBD 1 s after on: %v, want no reply", got)
	}
	g.advance(2 * time.Second)
	if got := g.takeReports(); len(got) != 1 || got[0].Kind != cec.Up {
		t.Errorf("reports %v, want Up", got)
	}
	if got := g.room.denonLine("SIBD"); !slices.Equal(got, []string{"SIBD"}) {
		t.Errorf("SIBD 3 s after on: %v", got)
	}
	if got := g.room.denonLine("SI?"); !slices.Equal(got, []string{"SIBD", "SVOFF"}) {
		t.Errorf("SI?: %v", got)
	}
	if got := g.power(5); got != "on" {
		t.Errorf("the Denon on the bus: %q, want on", got)
	}
	g.wantLogs("room: denon <- MV30", "room: denon: ignores MV30 (standby)",
		"room: denon <- PWON", "room: denon: on", "room: hdmi: the link of the Pi drops (hotplug)",
		"room: denon <- SIBD", "room: denon: ignores SIBD (it just turned on)",
		"room: hdmi: the link of the Pi is back",
		"room: denon <- SIBD", "room: denon: input BD")
}

func TestControl(t *testing.T) {
	g := newRig(t)
	g.room.Control("denon on")
	g.advance(3 * time.Second)
	g.takePushes()
	g.takeLogs()
	for _, c := range []struct{ line, reply string }{
		{"denon input sat/cbl", "ok"},
		{"denon volume 30.5", "ok"},
		{"denon mute on", "ok"},
		{"sky deep", "ok"},
		{"projector deep", "the projector has no deep standby"},
		{"lamp on", `unknown command "lamp": type help`},
		{"denon volume loud", "usage: denon volume N, such as 30 or 30.5"},
		{"", ""},
	} {
		if got := g.room.Control(c.line); got != c.reply {
			t.Errorf("%q: %q, want %q", c.line, got, c.reply)
		}
	}
	if got := g.takePushes(); !slices.Equal(got, []string{"SISAT/CBL", "MV305", "MUON"}) {
		t.Errorf("pushes %v", got)
	}
	g.wantLogs("room: denon: input SAT/CBL", "room: denon: volume 30.5", "room: denon: mute on",
		"room: sky: is in deep standby")
	if got := g.room.Control("help"); got != Help {
		t.Errorf("help: %q", got)
	}
	want := []string{
		"denon: on, input SAT/CBL, volume 30.5, muted, sound mode STEREO",
		"projector: standby, logical address 0",
		"sky: deep standby, not on the bus",
		"bluray: standby, logical address 8",
		"switch: asleep, not on the bus",
		"googletv: standby, logical address 12",
		"pc: on (the Pi)",
	}
	if got := g.room.Control("status"); got != strings.Join(want, "\n") {
		t.Errorf("status\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

func TestFaster(t *testing.T) {
	got := DefaultTimings().Faster(4)
	if got.ProjectorWarm != 9500*time.Millisecond || got.SkyOn != 3750*time.Millisecond || got.SkyDeep != 82500*time.Millisecond {
		t.Errorf("Faster(4): %+v", got)
	}
}

// The telnet server answers as the Denon does, and pushes the changes
// from Control.
func TestDenonTelnet(t *testing.T) {
	r := New(Options{Clock: clock.NewFake(time.Unix(0, 0)), Timings: testTimings()})
	if err := r.Listen(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Port())))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	rd := bufio.NewReader(c)
	read := func() string {
		t.Helper()
		l, err := rd.ReadString('\r')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(l, "\r")
	}
	if _, err := c.Write([]byte("PW?\r")); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "PWSTANDBY" {
		t.Errorf("PW?: %q", got)
	}
	r.Control("denon on")
	if got := read() + " " + read(); got != "ZMON PWON" {
		t.Errorf("push: %q", got)
	}
}

// testTimings are short delays, so each test reads as a script. The
// real delays are in DefaultTimings.
func testTimings() Timings {
	return Timings{
		DenonDeaf:     3 * time.Second,
		Hotplug:       3 * time.Second,
		ProjectorWarm: 20 * time.Second,
		ProjectorCool: 5 * time.Second,
		SkyJoin:       5 * time.Second,
		SkyOn:         15 * time.Second,
		SkyDeep:       60 * time.Second,
		SourceOn:      2 * time.Second,
		SourceOff:     time.Second,
	}
}
