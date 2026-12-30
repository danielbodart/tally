package denon

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/denon/denontest"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// rig is a client on a fake clock, against a fake receiver.
type rig struct {
	t   *testing.T
	rx  *denontest.Receiver
	clk *clock.Fake
	c   *Client

	mu   sync.Mutex
	logs []string
}

func newRig(t *testing.T, opts ...Option) *rig {
	t.Helper()
	rx, err := denontest.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rx.Close() })
	return dialRig(t, rx, opts...)
}

func dialRig(t *testing.T, rx *denontest.Receiver, opts ...Option) *rig {
	g := &rig{t: t, rx: rx, clk: clock.NewFake(t0)}
	opts = append([]Option{WithPort(rx.Port()), WithClock(g.clk), WithGap(0, 0), WithLog(func(m string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.logs = append(g.logs, m)
	})}, opts...)
	g.c = Dial(context.Background(), rx.Host(), opts...)
	t.Cleanup(func() { _ = g.c.Close() })
	return g
}

// until reads events until ok gives true, and gives that event.
func (g *rig) until(what string, ok func(Event) bool) Event {
	g.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case e, open := <-g.c.Events():
			if !open {
				g.t.Fatalf("events closed before %s", what)
			}
			if ok(e) {
				return e
			}
		case <-deadline:
			g.t.Fatalf("no event: %s", what)
		}
	}
}

// ready waits until the client has the replies to all the queries.
func (g *rig) ready() State {
	g.t.Helper()
	return g.until("the reply to SSSOD ?", func(e Event) bool { return e.Line == "SSSODSERVER USE" }).State
}

// advance moves the fake clock in steps until ok gives true.
func (g *rig) advance(step time.Duration, ok func() bool) {
	g.t.Helper()
	for range 200 {
		if ok() {
			return
		}
		g.clk.Advance(step)
		time.Sleep(2 * time.Millisecond)
	}
	g.t.Fatal("the condition never came")
}

func (g *rig) log() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.logs, "\n")
}

// The client sends the queries after the connect, and its state has
// the replies.
func TestConnectQueriesTheState(t *testing.T) {
	g := newRig(t)
	e := g.until("connected", func(e Event) bool { return e.Kind != Received })
	if e.Kind != Connected || !e.State.Connected {
		t.Fatalf("first event %+v", e)
	}
	s := g.ready()
	if got := g.rx.Got(); !slices.Equal(got, Queries()) {
		t.Errorf("queries %q", got)
	}
	if !s.HasPower || !s.On || s.Input != "AUX2" || !s.HasVolume || s.Volume != 25.5 || !s.HasMax || s.Max != 98 ||
		!s.HasMute || s.Muted || s.SoundMode != "STEREO" {
		t.Errorf("state %+v", s)
	}
	var got []string
	for _, in := range s.Inputs() {
		got = append(got, in.Code+"="+in.Name)
	}
	want := []string{"DVD=Playstation", "BD=Blu-ray", "TV=TV Audio", "SAT/CBL=Sky", "MPLAY=Google TV", "BT=Bluetooth",
		"GAME=Switch", "AUX1=AUX1", "AUX2=PC", "TUNER=Tuner", "IRADIO=Internet Radio", "SERVER=Media Server"}
	if !slices.Equal(got, want) {
		t.Errorf("inputs %q", got)
	}
	if s.Name("CD") != "CD" || s.Name("SAT/CBL") != "Sky" || s.Name("PHONO") != "PHONO" {
		t.Errorf("names %v", s.Names)
	}
	if !strings.Contains(g.log(), "denon 127.0.0.1: connected") {
		t.Errorf("log %q", g.log())
	}
}

// The input list comes from SSSOD only: SSFUN alone gives no list, as
// it also names the deleted inputs.
func TestInputsNeedSSSOD(t *testing.T) {
	var s State
	s.Apply(InputName{Code: "CD", Name: "CD"})
	s.Apply(InputName{Code: "AUX2", Name: "PC"})
	if got := s.Inputs(); len(got) != 0 {
		t.Errorf("inputs before SSSOD %+v", got)
	}
	s.Apply(InputUse{Code: "CD", Used: false})
	s.Apply(InputUse{Code: "BT", Used: true})
	s.Apply(InputUse{Code: "AUX2", Used: true})
	if got := s.Inputs(); !slices.Equal(got, []Source{{"BT", "Bluetooth"}, {"AUX2", "PC"}}) {
		t.Errorf("inputs %+v", got)
	}
}

// A push from the receiver is an event with its parse and the new
// state.
func TestPushEvents(t *testing.T) {
	g := newRig(t)
	g.ready()
	g.rx.Set("SIGAME")
	e := g.until("SIGAME", func(e Event) bool { return e.Kind == Received })
	if e.Line != "SIGAME" || e.Message != (Input{Code: "GAME"}) || e.State.Input != "GAME" {
		t.Errorf("event %+v", e)
	}
	g.rx.Set("MV455")
	e = g.until("MV", func(e Event) bool { return e.Kind == Received })
	if e.Message != (Volume{Level: 45.5}) || e.State.Volume != 45.5 {
		t.Errorf("event %+v", e)
	}
	g.rx.Push("PSDYNVOL MED")
	if e = g.until("other", func(e Event) bool { return e.Kind == Received }); e.Message != (Other{Line: "PSDYNVOL MED"}) {
		t.Errorf("event %+v", e)
	}
}

// Send writes the command with CR; the receiver's reply is an event.
func TestSend(t *testing.T) {
	g := newRig(t)
	g.ready()
	if err := g.c.Send(context.Background(), "SISAT/CBL"); err != nil {
		t.Fatal(err)
	}
	e := g.until("SISAT/CBL", func(e Event) bool { return e.Kind == Received })
	if e.State.Input != "SAT/CBL" {
		t.Errorf("event %+v", e)
	}
	if got := g.rx.Got(); got[len(got)-1] != "SISAT/CBL" {
		t.Errorf("got %q", got)
	}
	for _, bad := range []string{"", "PWON\rPWSTANDBY", "MV\n"} {
		if err := g.c.Send(context.Background(), bad); err == nil || errors.Is(err, ErrNotConnected) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// The client waits the gap between two commands, and the longer gap
// after PWON. It waits with a timer of the clock.
func TestGapBetweenCommands(t *testing.T) {
	g := newRig(t, WithGap(Gap, PowerOnGap))
	g.until("connected", func(e Event) bool { return e.Kind == Connected })
	for i := 1; i <= len(Queries()); i++ {
		if got := g.rx.WaitGot(i); len(got) != i {
			t.Fatalf("got %q", got)
		}
		time.Sleep(20 * time.Millisecond)
		if got := g.rx.Got(); len(got) != i {
			t.Fatalf("no gap after %d: %q", i, got)
		}
		g.clk.Advance(Gap)
	}
	g.ready()
	g.clk.Advance(Gap)
	sent := make(chan error, 2)
	go func() {
		sent <- g.c.Send(context.Background(), "PWON")
		sent <- g.c.Send(context.Background(), "SIGAME")
	}()
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	n := len(Queries()) + 1
	time.Sleep(20 * time.Millisecond)
	g.clk.Advance(PowerOnGap - time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	if got := g.rx.Got(); len(got) != n {
		t.Fatalf("no 1 s gap after PWON: %q", got)
	}
	g.clk.Advance(time.Millisecond)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if got := g.rx.WaitGot(n + 1); got[n] != "SIGAME" {
		t.Errorf("got %q", got)
	}
}

// The receiver takes one client only. While another client has it, the
// client is not connected: Send fails at once, and the client tries
// again with backoff. When the other client goes, it connects.
func TestOneClientOnly(t *testing.T) {
	rx, err := denontest.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rx.Close() })
	other, err := net.Dial("tcp", net.JoinHostPort(rx.Host(), strconv.Itoa(rx.Port())))
	if err != nil {
		t.Fatal(err)
	}
	rx.WaitAccepted(1)
	g := dialRig(t, rx)
	for rx.Refused() == 0 {
		time.Sleep(time.Millisecond)
	}
	if err := g.c.Send(context.Background(), "PW?"); !errors.Is(err, ErrNotConnected) {
		t.Errorf("send %v", err)
	}
	// Each attempt waits the backoff on the clock.
	g.advance(time.Second, func() bool { return rx.Refused() >= 2 })
	if n := strings.Count(g.log(), "no reply"); n != 1 {
		t.Errorf("the log gives the failure %d times: %q", n, g.log())
	}
	_ = other.Close()
	for rx.Connected() {
		time.Sleep(time.Millisecond)
	}
	done := make(chan Event, 1)
	go func() { done <- g.until("connected", func(e Event) bool { return e.Kind == Connected }) }()
	g.advance(time.Second, func() bool { return len(done) == 1 })
	g.ready()
}

// A dropped connection is the event Disconnected; the client connects
// again after the backoff and queries again.
func TestReconnect(t *testing.T) {
	g := newRig(t)
	g.ready()
	g.rx.Drop()
	e := g.until("disconnected", func(e Event) bool { return e.Kind != Received })
	if e.Kind != Disconnected || e.State.Connected || e.Err == nil {
		t.Fatalf("event %+v", e)
	}
	if err := g.c.Send(context.Background(), "PW?"); !errors.Is(err, ErrNotConnected) {
		t.Errorf("send %v", err)
	}
	done := make(chan Event, 1)
	go func() { done <- g.until("connected", func(e Event) bool { return e.Kind == Connected }) }()
	g.advance(time.Second, func() bool { return len(done) == 1 })
	if s := g.ready(); s.Input != "AUX2" {
		t.Errorf("state %+v", s)
	}
	if got := g.rx.Got(); len(got) != 2*len(Queries()) {
		t.Errorf("got %q", got)
	}
}

// When nothing arrives for 30 s, the client sends PW?. When nothing
// arrives for 60 s, it connects again.
func TestQuiet(t *testing.T) {
	g := newRig(t)
	g.ready()
	n := len(g.rx.Got())
	g.rx.Silent(true)
	g.clk.Advance(QuietPoll - time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	if len(g.rx.Got()) != n {
		t.Fatal("a poll before 30 s")
	}
	g.clk.Advance(time.Millisecond)
	if got := g.rx.WaitGot(n + 1); got[n] != "PW?" {
		t.Fatalf("got %q", got)
	}
	g.clk.Advance(QuietLimit - QuietPoll)
	e := g.until("disconnected", func(e Event) bool { return e.Kind == Disconnected })
	if !strings.Contains(e.Err.Error(), "no line from the receiver for 1m0s") {
		t.Errorf("err %v", e.Err)
	}
}

// Close fails a Send that waits, and closes the events.
func TestClose(t *testing.T) {
	g := newRig(t, WithGap(time.Hour, time.Hour))
	g.until("connected", func(e Event) bool { return e.Kind == Connected })
	sent := make(chan error, 1)
	go func() { sent <- g.c.Send(context.Background(), "PWON") }()
	time.Sleep(20 * time.Millisecond)
	_ = g.c.Close()
	if err := <-sent; !errors.Is(err, ErrClosed) && !errors.Is(err, ErrConnectionLost) {
		t.Errorf("send %v", err)
	}
	for range g.c.Events() {
	}
	if err := g.c.Send(context.Background(), "PW?"); !errors.Is(err, ErrClosed) {
		t.Errorf("send after close %v", err)
	}
}

// A Send whose ctx ends while it waits for the gap does not go out.
func TestSendCancel(t *testing.T) {
	g := newRig(t, WithGap(time.Hour, time.Hour))
	g.until("connected", func(e Event) bool { return e.Kind == Connected })
	ctx, cancel := context.WithCancel(context.Background())
	sent := make(chan error, 1)
	go func() { sent <- g.c.Send(ctx, "PWON") }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-sent; !errors.Is(err, context.Canceled) {
		t.Errorf("send %v", err)
	}
	for range len(Queries()) {
		g.clk.Advance(time.Hour)
	}
	time.Sleep(20 * time.Millisecond)
	if got := g.rx.Got(); slices.Contains(got, "PWON") {
		t.Errorf("got %q", got)
	}
}
