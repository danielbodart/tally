package atem

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/atem"
	"github.com/danielbodart/tally/internal/provider"
)

// fakeClient is an ATEM client that the test drives.
type fakeClient struct {
	events chan atem.Event
	mu     sync.Mutex
	sent   [][]atem.Command
	err    error
	closed bool
}

func (c *fakeClient) Events() <-chan atem.Event { return c.events }
func (c *fakeClient) Send(ctx context.Context, cmds ...atem.Command) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, cmds)
	return c.err
}
func (c *fakeClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.events)
	}
	return nil
}

type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) log(s string) { l.mu.Lock(); l.lines = append(l.lines, s); l.mu.Unlock() }
func (l *logs) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

func next(t *testing.T, ch <-chan provider.FadeStatus) provider.FadeState {
	t.Helper()
	select {
	case s, ok := <-ch:
		if !ok {
			t.Fatal("States closed")
		}
		return s.State
	case <-time.After(10 * time.Second):
		t.Fatal("no state")
	}
	return ""
}

func ftb(black, fading bool) atem.State {
	var s atem.State
	s.MixEffects = 1
	s.FadeToBlack[0] = atem.FadeToBlack{Known: true, FadeState: atem.FadeState{FullyBlack: black, InTransition: fading}}
	return s
}

func TestStates(t *testing.T) {
	c := &fakeClient{events: make(chan atem.Event, 16)}
	l := &logs{}
	var gotLog func(string)
	f := newFade("atem.local", l.log, func(log func(string)) client { gotLog = log; return c })
	ch := f.States()
	if s := next(t, ch); s != provider.FadeOffline {
		t.Fatalf("first %q", s)
	}
	// State before the whole dump is offline: no new value.
	c.events <- atem.Event{Kind: atem.Received, State: ftb(false, false)}
	c.events <- atem.Event{Kind: atem.Connected, State: ftb(false, false)}
	if s := next(t, ch); s != provider.FadeLive {
		t.Fatalf("got %q", s)
	}
	c.events <- atem.Event{Kind: atem.Received, State: ftb(false, false)} // no change
	c.events <- atem.Event{Kind: atem.Received, State: ftb(false, true)}
	if s := next(t, ch); s != provider.FadeTransition {
		t.Fatalf("got %q", s)
	}
	c.events <- atem.Event{Kind: atem.Received, State: ftb(true, false)}
	if s := next(t, ch); s != provider.FadeBlack {
		t.Fatalf("got %q", s)
	}
	c.events <- atem.Event{Kind: atem.Disconnected, State: ftb(true, false)}
	if s := next(t, ch); s != provider.FadeOffline {
		t.Fatalf("got %q", s)
	}
	// Connected, but no FtbS for mix effect 1: offline.
	c.events <- atem.Event{Kind: atem.Connected}
	c.events <- atem.Event{Kind: atem.Received, State: ftb(false, false)}
	if s := next(t, ch); s != provider.FadeLive {
		t.Fatalf("got %q", s)
	}
	gotLog("bad command")
	f.Close()
	for range ch {
	}
	want := []string{"atem atem.local: connected", "atem atem.local: disconnected", "atem atem.local: connected", "atem atem.local: bad command"}
	if got := l.get(); !slices.Equal(got, want) {
		t.Errorf("logs %q, want %q", got, want)
	}
}

func TestToggle(t *testing.T) {
	c := &fakeClient{events: make(chan atem.Event, 16)}
	f := newFade("10.0.0.9", nil, func(func(string)) client { return c })
	ch := f.States()
	next(t, ch)
	if err := f.Toggle(context.Background()); err == nil || err.Error() != "atem 10.0.0.9 is offline" {
		t.Fatalf("offline toggle: %v", err)
	}
	c.events <- atem.Event{Kind: atem.Connected, State: ftb(false, false)}
	next(t, ch)
	if err := f.Toggle(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.err = errors.New("atem: connection lost before the command was acknowledged")
	if err := f.Toggle(context.Background()); err != c.err {
		t.Fatalf("got %v", err)
	}
	want := []atem.Command{atem.FadeAuto(0)}
	for _, s := range c.sent {
		if len(s) != 1 || s[0].Name != want[0].Name || !slices.Equal(s[0].Data, want[0].Data) {
			t.Errorf("sent %+v", s)
		}
	}
	if len(c.sent) != 2 {
		t.Errorf("%d sends", len(c.sent))
	}
	f.Close()
	f.Close()
}

func TestCloseWhileNobodyReads(t *testing.T) {
	c := &fakeClient{events: make(chan atem.Event, 16)}
	f := newFade("x", nil, func(func(string)) client { return c })
	c.events <- atem.Event{Kind: atem.Connected, State: ftb(false, false)}
	c.events <- atem.Event{Kind: atem.Received, State: ftb(true, false)}
	f.Close() // the first state is not read, and follow may wait to send
	for range f.States() {
	}
}

// TestRealClient runs the adapter over the real client and a small fake
// switcher on loopback UDP: connect, the state dump, a toggle and its ack.
func TestRealClient(t *testing.T) {
	sw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer sw.Close()
	port := sw.LocalAddr().(*net.UDPAddr).Port
	l := &logs{}
	f := newFade("127.0.0.1", l.log, func(log func(string)) client {
		return atem.Dial(context.Background(), "127.0.0.1", atem.WithPort(port), atem.WithLog(log))
	})
	defer f.Close()
	ch := f.States()
	next(t, ch)

	read := func() ([]byte, *net.UDPAddr) {
		t.Helper()
		buf := make([]byte, 2048)
		_ = sw.SetReadDeadline(time.Now().Add(10 * time.Second))
		n, from, err := sw.ReadFromUDP(buf)
		if err != nil {
			t.Fatal(err)
		}
		return buf[:n], from
	}
	const session = 0x8123
	send := func(to *net.UDPAddr, flags uint8, ack, id uint16, payload []byte) {
		t.Helper()
		b := make([]byte, 12+len(payload))
		binary.BigEndian.PutUint16(b[0:], uint16(flags)<<11|uint16(len(b)))
		binary.BigEndian.PutUint16(b[2:], session)
		binary.BigEndian.PutUint16(b[4:], ack)
		binary.BigEndian.PutUint16(b[10:], id)
		copy(b[12:], payload)
		if _, err := sw.WriteToUDP(b, to); err != nil {
			t.Fatal(err)
		}
	}
	cmd := func(name string, data ...byte) []byte {
		b := make([]byte, 8, 8+len(data))
		binary.BigEndian.PutUint16(b, uint16(8+len(data)))
		copy(b[4:], name)
		return append(b, data...)
	}
	const (
		ackRequest = 0x01
		newSession = 0x02
		ackReply   = 0x10
	)
	_, client := read() // hello
	send(client, newSession, 0, 0, []byte{2, 0, 0, 0xa1, 0, 0, 0, 0})
	read() // the ack of the hello reply
	var dump []byte
	dump = append(dump, cmd("_ver", 0, 2, 0, 30)...)
	dump = append(dump, cmd("_top", 1, 8, 1, 1, 0, 1)...)
	dump = append(dump, cmd("FtbS", 0, 0, 0, 0)...)
	dump = append(dump, cmd("InCm", 1, 0, 0, 0)...)
	send(client, ackRequest, 0, 1, dump)
	if s := next(t, ch); s != provider.FadeLive {
		t.Fatalf("got %q", s)
	}

	errc := make(chan error, 1)
	go func() { errc <- f.Toggle(context.Background()) }()
	for {
		p, _ := read()
		if len(p) > 12 && string(p[16:20]) == "FtbA" {
			send(client, ackReply, binary.BigEndian.Uint16(p[10:]), 0, nil)
			break
		}
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	send(client, ackRequest, 0, 2, cmd("FtbS", 0, 1, 0, 0))
	if s := next(t, ch); s != provider.FadeBlack {
		t.Fatalf("got %q", s)
	}
	if got := l.get(); !slices.Equal(got, []string{"atem 127.0.0.1: connected"}) {
		t.Errorf("logs %q", got)
	}
}

// A fade that runs sends its frames; the status that the reader did not
// take merges into the newest.
func TestFadeFrames(t *testing.T) {
	c := &fakeClient{events: make(chan atem.Event, 16)}
	f := newFade("x", nil, func(func(string)) client { return c })
	defer f.Close()
	ch := f.States()
	next(t, ch)
	fading := func(remaining uint8) atem.State {
		s := ftb(false, true)
		s.FadeToBlack[0].FramesRemaining = remaining
		s.FadeToBlack[0].Rate = 25
		return s
	}
	c.events <- atem.Event{Kind: atem.Connected, State: fading(20)}
	waitFor := func(want provider.FadeStatus) {
		t.Helper()
		for {
			select {
			case s := <-ch:
				if s == want {
					return
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("no %+v", want)
			}
		}
	}
	waitFor(provider.FadeStatus{State: provider.FadeTransition, Remaining: 20, Rate: 25})
	for r := uint8(19); r > 0; r-- {
		c.events <- atem.Event{Kind: atem.Received, State: fading(r)}
	}
	waitFor(provider.FadeStatus{State: provider.FadeTransition, Remaining: 1, Rate: 25})
	if p, ok := (provider.FadeStatus{State: provider.FadeTransition, Remaining: 5, Rate: 25}).Progress(); !ok || p != 0.8 {
		t.Errorf("progress %v %v", p, ok)
	}
	if _, ok := (provider.FadeStatus{State: provider.FadeTransition, Remaining: 5}).Progress(); ok {
		t.Error("progress with no rate")
	}
	if _, ok := (provider.FadeStatus{State: provider.FadeBlack}).Progress(); ok {
		t.Error("progress with no fade")
	}
}
