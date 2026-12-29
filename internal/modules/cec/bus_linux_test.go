package cec

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	wire "github.com/danielbodart/tally/driver/cec"
)

// fakePort is an adapter that the test moves.
type fakePort struct {
	path   string
	pa     wire.PhysAddr
	claim  error
	msgs   chan wire.Message
	events chan wire.Event
	done   chan struct{}

	mu     sync.Mutex
	sent   []string
	nack   map[wire.LogAddr]bool
	txErr  error
	closed bool
}

func newPort(path string, pa wire.PhysAddr) *fakePort {
	return &fakePort{path: path, pa: pa, msgs: make(chan wire.Message), events: make(chan wire.Event),
		done: make(chan struct{}), nack: map[wire.LogAddr]bool{}}
}

func (p *fakePort) Path() string { return p.path }
func (p *fakePort) Info() (wire.Info, error) {
	return wire.Info{Driver: "vc4_hdmi", PhysAddr: p.pa}, nil
}
func (p *fakePort) Claim(string) (wire.LogAddr, error) {
	if p.claim != nil {
		return 0, p.claim
	}
	return wire.Record1, nil
}
func (p *fakePort) Follow() error { return nil }
func (p *fakePort) Transmit(_ context.Context, m wire.Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	m.From = wire.Record1
	p.sent = append(p.sent, m.String())
	switch {
	case p.txErr != nil:
		return p.txErr
	case p.nack[m.To]:
		return wire.ErrNoAck
	}
	return nil
}
func (p *fakePort) Messages() <-chan wire.Message { return p.msgs }
func (p *fakePort) Events() <-chan wire.Event     { return p.events }
func (p *fakePort) Done() <-chan struct{}         { return p.done }
func (p *fakePort) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.msgs)
		close(p.events)
		close(p.done)
	}
	return nil
}

func (p *fakePort) took() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.sent
	p.sent = nil
	return out
}

func (p *fakePort) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// busRig is the bus on fake ports and a fake clock.
type busRig struct {
	t       *testing.T
	clk     *clock.Fake
	b       *bus
	reports chan Report
	mu      sync.Mutex
	logs    []string
	ports   map[string][]*fakePort
	opened  chan string
}

func newBusRig(t *testing.T, s Setup, ports map[string][]*fakePort) *busRig {
	g := &busRig{t: t, clk: clock.NewFake(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)), reports: make(chan Report, 64),
		ports: ports, opened: make(chan string, 64)}
	open := func(path string) (port, error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		l := g.ports[path]
		if len(l) == 0 {
			return nil, errors.New("cannot open " + path)
		}
		p := l[0]
		g.ports[path] = l[1:]
		g.opened <- path
		return p, nil
	}
	list := func() []string { return []string{"/dev/cec0", "/dev/cec1"} }
	log := func(s string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.logs = append(g.logs, s)
	}
	g.b = newBus(s, log, func(r Report) { g.reports <- r }, g.clk, open, list)
	t.Cleanup(func() { _ = g.b.Close() })
	return g
}

func (g *busRig) next() Report {
	g.t.Helper()
	return <-g.reports
}

func (g *busRig) taken() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.logs
	g.logs = nil
	return out
}

// backoff waits until the bus waits for its backoff, then ends it.
func (g *busRig) backoff(d time.Duration) {
	for g.clk.Pending() == 0 {
		runtime.Gosched()
	}
	g.clk.Advance(d)
}

// "auto" picks the adapter with an HDMI link. The bus answers the power
// poll to it, and reports the messages of the devices.
func TestTheBusPicksTheLinkedAdapterAndReports(t *testing.T) {
	cec0, cec1 := newPort("/dev/cec0", wire.InvalidPhysAddr), newPort("/dev/cec1", 0x1600)
	g := newBusRig(t, Setup{Adapter: "auto", OSDName: "tally"}, map[string][]*fakePort{"/dev/cec0": {cec0}, "/dev/cec1": {cec1}})
	if r := g.next(); r != (Report{Kind: Up, Adapter: "/dev/cec1", Self: 1, Path: "1.6.0.0"}) {
		t.Fatalf("up %+v", r)
	}
	if !cec0.isClosed() {
		t.Error("the adapter with no link is open")
	}
	in := func(s string) {
		m, err := wire.ParseHex(s)
		if err != nil {
			t.Fatal(err)
		}
		cec1.msgs <- m
	}
	for _, c := range []struct {
		in   string
		want Report
	}{
		{"4f:84:11:00:04", Report{Kind: PathReport, From: 4, Path: "1.1.0.0", Type: "playback"}},
		{"41:90:01", Report{Kind: PowerReport, From: 4, Power: "standby"}},
		{"41:47:53:6b:79", Report{Kind: NameReport, From: 4, Name: "Sky"}},
		{"4f:87:08:00:46", Report{Kind: VendorReport, From: 4, Vendor: "080046"}},
		{"4f:82:11:00", Report{Kind: ActiveReport, From: 4, Path: "1.1.0.0"}},
		{"5f:80:11:00:14:00", Report{Kind: ActiveReport, From: 5, Path: "1.4.0.0"}},
		{"4f:9d:11:00", Report{Kind: InactiveReport, From: 4, Path: "1.1.0.0"}},
	} {
		in(c.in)
		if r := g.next(); r != c.want {
			t.Errorf("%s: %+v, want %+v", c.in, r, c.want)
		}
	}
	// The power poll to tally gets "on"; a key to tally gets Feature
	// Abort. A message after them shows that the answers went first.
	in("41:8f")
	in("41:44:44")
	in("4f:84:11:00:04")
	g.next()
	if got := cec1.took(); !slices.Equal(got, []string{"14:90:00", "14:00:44:00"}) {
		t.Errorf("answers %q", got)
	}
	if logs := g.taken(); !slices.Equal(logs, []string{"cec: /dev/cec1: logical address 1 at 1.6.0.0"}) {
		t.Errorf("logs %q", logs)
	}
}

func TestTheBusSends(t *testing.T) {
	p := newPort("/dev/cec0", 0x1600)
	g := newBusRig(t, Setup{Adapter: "/dev/cec0", OSDName: "tally"}, map[string][]*fakePort{"/dev/cec0": {p}})
	g.next()
	ctx := context.Background()
	p.nack[8] = true
	for _, c := range []struct {
		c     Command
		acked bool
		sent  []string
	}{
		{Command{Op: AskPath, To: 4}, true, []string{"14:83"}},
		{Command{Op: AskPower, To: 0}, true, []string{"10:8f"}},
		{Command{Op: AskName, To: 5}, true, []string{"15:46"}},
		{Command{Op: SendStandby, To: 15}, true, []string{"1f:36"}},
		{Command{Op: SendImageViewOn, To: 0}, true, []string{"10:04"}},
		{Command{Op: SendKey, To: 4, Key: "pause"}, true, []string{"14:44:46", "14:45"}},
		{Command{Op: SendRaw, Raw: "1F:86:11:00"}, true, []string{"1f:86:11:00"}},
		{Command{Op: AskPower, To: 8}, false, []string{"18:8f"}},
		{Command{Op: SendKey, To: 8, Key: "play"}, false, []string{"18:44:44"}},
	} {
		acked, err := g.b.Send(ctx, c.c)
		if err != nil || acked != c.acked {
			t.Errorf("%+v: %v %v", c.c, acked, err)
		}
		if got := p.took(); !slices.Equal(got, c.sent) {
			t.Errorf("%+v: sent %q, want %q", c.c, got, c.sent)
		}
	}
	if _, err := g.b.Send(ctx, Command{Op: SendKey, To: 4, Key: "jump"}); err == nil || err.Error()[:15] != `unknown key "ju` {
		t.Errorf("bad key: %v", err)
	}
	if _, err := g.b.Send(ctx, Command{Op: SendRaw, Raw: "1x"}); err == nil {
		t.Error("bad raw: no error")
	}
	p.mu.Lock()
	p.txErr = errors.New("cec: transmit 10:8f: arbitration lost")
	p.mu.Unlock()
	if _, err := g.b.Send(ctx, Command{Op: AskPower, To: 0}); err == nil || err.Error() != "transmit 10:8f: arbitration lost" {
		t.Errorf("tx error: %v", err)
	}
}

// Another program on the adapter is a Down, with its reason in the log
// once. The bus tries again with backoff, and takes the adapter when it
// is free. When another program takes the address, the bus is Down and
// opens again.
func TestTheBusDoesNotTakeTheAdapter(t *testing.T) {
	busy := &wire.InUseError{OSDName: "CECTester", LogAddrs: []wire.LogAddr{1}}
	p1, p2, p3 := newPort("/dev/cec0", 0x1600), newPort("/dev/cec0", 0x1600), newPort("/dev/cec0", 0x1600)
	p1.claim, p2.claim = busy, busy
	p4 := newPort("/dev/cec0", 0x1600)
	g := newBusRig(t, Setup{Adapter: "/dev/cec0", OSDName: "tally"}, map[string][]*fakePort{"/dev/cec0": {p1, p2, p3, p4}})
	want := "/dev/cec0: " + busy.Error()
	if r := g.next(); r != (Report{Kind: Down, Reason: want}) {
		t.Fatalf("down %+v", r)
	}
	g.backoff(time.Second)
	if r := g.next(); r.Kind != Down {
		t.Fatalf("down %+v", r)
	}
	if logs := g.taken(); !slices.Equal(logs, []string{"cec: " + want}) {
		t.Errorf("logs %q", logs)
	}
	g.backoff(2 * time.Second)
	if r := g.next(); r.Kind != Up {
		t.Fatalf("up %+v", r)
	}
	p3.mu.Lock()
	p3.txErr = wire.ErrNotClaimed
	p3.mu.Unlock()
	if _, err := g.b.Send(context.Background(), Command{Op: AskPower, To: 0}); err != errOffline {
		t.Errorf("send: %v", err)
	}
	if r := g.next(); r != (Report{Kind: Down, Reason: "/dev/cec0: another program took the logical address"}) {
		t.Errorf("lost %+v", r)
	}
	if !p3.isClosed() {
		t.Error("the lost adapter is open")
	}
	g.backoff(4 * time.Second)
	if r := g.next(); r.Kind != Up {
		t.Errorf("up again %+v", r)
	}
	_ = g.b.Close()
	if !p4.isClosed() {
		t.Error("Close left the adapter open")
	}
}

// A failure of one message, such as a bad cec.raw frame or a lost
// status, fails only that Send: the bus stays up.
func TestAFailedSendKeepsTheBus(t *testing.T) {
	p := newPort("/dev/cec0", 0x1600)
	g := newBusRig(t, Setup{Adapter: "/dev/cec0", OSDName: "tally"}, map[string][]*fakePort{"/dev/cec0": {p}})
	g.next()
	for _, e := range []error{
		errors.New("cec: /dev/cec0: transmit 1f:36:00: invalid argument"),
		errors.New("cec: transmit 10:8f: " + wire.ErrStatusLost.Error()),
	} {
		p.mu.Lock()
		p.txErr = e
		p.mu.Unlock()
		if _, err := g.b.Send(context.Background(), Command{Op: SendRaw, Raw: "1f:36:00"}); err == nil {
			t.Errorf("%v: no error", e)
		}
	}
	p.mu.Lock()
	p.txErr = nil
	p.mu.Unlock()
	if ok, err := g.b.Send(context.Background(), Command{Op: AskPower, To: 0}); !ok || err != nil {
		t.Errorf("after the failures: %v %v", ok, err)
	}
	select {
	case r := <-g.reports:
		t.Errorf("a report: %+v", r)
	default:
	}
	if p.isClosed() {
		t.Error("the adapter closed")
	}
}

// When the logical addresses of the adapter no longer have tally's, the
// bus is Down and opens again. A lost-messages event changes nothing.
func TestAnotherProgramTakesTheAddress(t *testing.T) {
	p1, p2 := newPort("/dev/cec0", 0x1600), newPort("/dev/cec0", 0x1600)
	g := newBusRig(t, Setup{Adapter: "/dev/cec0", OSDName: "tally"}, map[string][]*fakePort{"/dev/cec0": {p1, p2}})
	g.next()
	p1.events <- wire.Event{Kind: wire.EventState, PhysAddr: 0x1600, LogAddrMask: 0, Initial: true}
	p1.events <- wire.Event{Kind: wire.EventLost, Lost: 3}
	p1.events <- wire.Event{Kind: wire.EventState, PhysAddr: 0x1600, LogAddrMask: 1 << 1}
	p1.events <- wire.Event{Kind: wire.EventState, PhysAddr: 0x1600, LogAddrMask: 1 << 4}
	if r := g.next(); r != (Report{Kind: Down, Reason: "/dev/cec0: another program took the logical address"}) {
		t.Fatalf("down %+v", r)
	}
	g.backoff(time.Second)
	if r := g.next(); r.Kind != Up {
		t.Errorf("up %+v", r)
	}
}
