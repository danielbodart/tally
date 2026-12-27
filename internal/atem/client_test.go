package atem

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
)

// guard limits each wait on the network, so a broken test fails and does
// not hang. No test waits for time to pass: the fake clock moves the time.
const guard = 10 * time.Second

var start = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// fakeClock gives clock.Fake the Clock interface of this package.
type fakeClock struct{ *clock.Fake }

func (f fakeClock) AfterFunc(d time.Duration, fn func()) Timer { return f.Fake.AfterFunc(d, fn) }

// switcher is a fake ATEM on a loopback UDP socket.
type switcher struct {
	t      *testing.T
	conn   *net.UDPConn
	probe  *net.UDPConn
	client *net.UDPAddr
}

func newSwitcher(t *testing.T, ip string) *switcher {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)})
	if err != nil {
		t.Fatal(err)
	}
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); probe.Close() })
	return &switcher{t: t, conn: conn, probe: probe}
}

func (s *switcher) port() int { return s.conn.LocalAddr().(*net.UDPAddr).Port }

type packet struct {
	header
	payload []byte
	raw     []byte
}

func (p packet) isHello() bool { return string(p.raw) == hello }

// recv reads the next packet from the client.
func (s *switcher) recv() packet {
	s.t.Helper()
	p, ok := s.read()
	if !ok {
		s.t.Fatal("the probe came, not a packet from the client")
	}
	return p
}

func (s *switcher) read() (packet, bool) {
	s.t.Helper()
	buf := make([]byte, 2048)
	_ = s.conn.SetReadDeadline(time.Now().Add(guard))
	n, from, err := s.conn.ReadFromUDP(buf)
	if err != nil {
		s.t.Fatalf("no packet from the client: %v", err)
	}
	if from.Port == s.probe.LocalAddr().(*net.UDPAddr).Port {
		return packet{}, false
	}
	s.client = from
	h, ok := parseHeader(buf[:n])
	if !ok || int(h.length) != n {
		s.t.Fatalf("bad packet %x", buf[:n])
	}
	raw := append([]byte(nil), buf[:n]...)
	return packet{h, raw[headerSize:], raw}, true
}

// drain gives the packets that the client sent up to now. The probe
// sends a marker after them over loopback, so the order tells that no
// other packet came.
func (s *switcher) drain() []packet {
	s.t.Helper()
	if _, err := s.probe.WriteToUDP([]byte("probe"), s.conn.LocalAddr().(*net.UDPAddr)); err != nil {
		s.t.Fatal(err)
	}
	var out []packet
	for {
		p, ok := s.read()
		if !ok {
			return out
		}
		out = append(out, p)
	}
}

// quiet checks that the client sent nothing.
func (s *switcher) quiet() {
	s.t.Helper()
	if ps := s.drain(); len(ps) != 0 {
		s.t.Fatalf("the client sent %d packets: %+v", len(ps), ps)
	}
}

func (s *switcher) send(h header, payload []byte) {
	s.t.Helper()
	if _, err := s.conn.WriteToUDP(h.packet(payload), s.client); err != nil {
		s.t.Fatal(err)
	}
}

func payload(cmds ...Command) []byte {
	var b []byte
	for _, c := range cmds {
		b = appendCommand(b, c)
	}
	return b
}

const session = 0x8123

// The commands of a short state dump of an ATEM Mini Pro.
var (
	cmdVer    = Command{Name: "_ver", Data: []byte{0, 2, 0, 30}}
	cmdTop    = Command{Name: "_top", Data: []byte{1, 8, 1, 1, 0, 1}}
	cmdLive   = Command{Name: "FtbS", Data: []byte{0, 0, 0, 0}}
	cmdBlack  = Command{Name: "FtbS", Data: []byte{0, 1, 0, 0}}
	cmdFading = Command{Name: "FtbS", Data: []byte{0, 0, 1, 20}}
	cmdInCm   = Command{Name: "InCm", Data: []byte{1, 0, 0, 0}}
)

type harness struct {
	t     *testing.T
	sw    *switcher
	clk   *clock.Fake
	c     *Client
	steps chan struct{}
	logs  chan string
}

func newHarness(t *testing.T, opts ...Option) *harness {
	t.Helper()
	h := &harness{
		t:     t,
		sw:    newSwitcher(t, "127.0.0.1"),
		clk:   clock.NewFake(start),
		steps: make(chan struct{}, 1<<16),
		logs:  make(chan string, 1024),
	}
	opts = append([]Option{
		WithPort(h.sw.port()),
		WithClock(fakeClock{h.clk}),
		WithLog(func(m string) { h.logs <- m }),
		func(o *options) { o.step = func() { h.steps <- struct{}{} } },
	}, opts...)
	h.c = Dial(context.Background(), "127.0.0.1", opts...)
	t.Cleanup(func() { h.c.Close() })
	return h
}

// handled waits until the client has handled n packets.
func (h *harness) handled(n int) {
	h.t.Helper()
	for range n {
		select {
		case <-h.steps:
		case <-time.After(guard):
			h.t.Fatal("the client did not handle a packet")
		}
	}
}

// deliver sends a packet to the client and waits until it is handled.
func (h *harness) deliver(hd header, p []byte) {
	h.t.Helper()
	h.sw.send(hd, p)
	h.handled(1)
}

func (h *harness) event() Event {
	h.t.Helper()
	select {
	case e, ok := <-h.c.Events():
		if !ok {
			h.t.Fatal("events closed")
		}
		return e
	case <-time.After(guard):
		h.t.Fatal("no event")
	}
	return Event{}
}

// events reads n events.
func (h *harness) events(n int) []Event {
	h.t.Helper()
	out := make([]Event, n)
	for i := range out {
		out[i] = h.event()
	}
	return out
}

// handshake answers the hello. The reply has packet id `first`.
func (h *harness) handshake(first uint16) {
	h.t.Helper()
	if p := h.sw.recv(); !p.isHello() {
		h.t.Fatalf("not a hello: %x", p.raw)
	}
	h.deliver(header{flags: flagNewSessionID, session: 0x1234, packetID: first}, []byte{2, 0, 0, 0xa1, 0, 0, 0, 0})
	ack := h.sw.recv()
	if ack.flags != flagAckReply || ack.session != 0x1234 || ack.ackID != first || len(ack.payload) != 0 {
		h.t.Fatalf("not the ack of the handshake: %+v", ack)
	}
}

// connect does the handshake and sends a state dump in packet 1. It
// reads the events of the dump and checks the ack.
func (h *harness) connect(dump ...Command) Event {
	h.t.Helper()
	if len(dump) == 0 {
		dump = []Command{cmdVer, cmdTop, cmdLive, cmdInCm}
	}
	h.handshake(0)
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 1}, payload(dump...))
	h.clk.Advance(ackDelay)
	h.expectAck(1)
	evs := h.events(len(dump) + 1)
	last := evs[len(evs)-1]
	if last.Kind != Connected {
		h.t.Fatalf("last event %v, want connected", last.Kind)
	}
	return last
}

func (h *harness) expectAck(id uint16) {
	h.t.Helper()
	ack := h.sw.recv()
	if ack.flags != flagAckReply || ack.ackID != id || ack.session != session {
		h.t.Fatalf("got %+v, want an ack of %d", ack.header, id)
	}
}

// sendAsync calls Send in a goroutine.
func (h *harness) sendAsync(cmds ...Command) <-chan error {
	errc := make(chan error, 1)
	go func() { errc <- h.c.Send(context.Background(), cmds...) }()
	return errc
}

func waitErr(t *testing.T, errc <-chan error) error {
	t.Helper()
	select {
	case err := <-errc:
		return err
	case <-time.After(guard):
		t.Fatal("Send did not return")
	}
	return nil
}

func TestConnectGivesTheStateDumpThenConnected(t *testing.T) {
	h := newHarness(t)
	h.handshake(0)
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 1}, payload(cmdVer, cmdTop, cmdBlack, cmdInCm))
	// The ack waits 5 ms for more packets.
	h.sw.quiet()
	h.clk.Advance(ackDelay - time.Millisecond)
	h.sw.quiet()
	h.clk.Advance(time.Millisecond)
	h.expectAck(1)

	evs := h.events(5)
	names := []string{}
	for _, e := range evs[:4] {
		if e.Kind != Received {
			t.Fatalf("got %v, want received", e.Kind)
		}
		names = append(names, e.Command.Name)
	}
	if got := names[0] + names[1] + names[2] + names[3]; got != "_ver_topFtbSInCm" {
		t.Fatalf("commands %v", names)
	}
	if evs[1].State.MixEffects != 1 || evs[1].State.FadeToBlack[0].Known {
		t.Fatalf("state after _top %+v", evs[1].State)
	}
	want := State{ProtocolVersion: 0x0002001e, MixEffects: 1}
	want.FadeToBlack[0] = FadeToBlack{Known: true, FadeState: FadeState{FullyBlack: true}}
	if evs[4].Kind != Connected || evs[4].State != want {
		t.Fatalf("got %+v, want connected with %+v", evs[4], want)
	}
}

func TestStateChangesAfterConnect(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2}, payload(cmdFading))
	e := h.event()
	if e.Kind != Received || e.Command.Name != "FtbS" || !e.State.FadeToBlack[0].InTransition || e.State.FadeToBlack[0].FramesRemaining != 20 {
		t.Fatalf("got %+v", e)
	}
}

func TestAckAfter16PacketsWithoutTheTimer(t *testing.T) {
	h := newHarness(t)
	h.connect()
	for id := uint16(2); id < 2+maxPacketsPerAck-1; id++ {
		h.deliver(header{flags: flagAckRequest, session: session, packetID: id}, nil)
	}
	h.sw.quiet()
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2 + maxPacketsPerAck - 1}, nil)
	h.expectAck(2 + maxPacketsPerAck - 1)
	// The batch is sent, so the timer has nothing more to ack.
	h.clk.Advance(ackDelay)
	h.sw.quiet()
}

func TestPacketsOutOfOrderComeInOrder(t *testing.T) {
	h := newHarness(t)
	h.connect()
	cmd := func(n byte) []byte { return payload(Command{Name: "Test", Data: []byte{n}}) }
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 4}, cmd(4))
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 3}, cmd(3))
	// A duplicate of a held packet is kept once.
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 4}, cmd(4))
	h.sw.quiet()
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2}, cmd(2))
	// The gap is filled: the ack goes at once.
	h.expectAck(4)
	for _, want := range []byte{2, 3, 4} {
		if e := h.event(); e.Command.Data[0] != want {
			t.Fatalf("got %+v, want data %d", e, want)
		}
	}
}

func TestDuplicateOfAnAckedPacketIsAckedAgain(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.deliver(header{flags: flagAckRequest | flagIsRetransmit, session: session, packetID: 1}, payload(cmdVer, cmdTop, cmdLive, cmdInCm))
	h.clk.Advance(ackDelay)
	h.expectAck(1)
	// The commands are not given again.
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2}, payload(cmdBlack))
	if e := h.event(); e.Command.Name != "FtbS" || !e.State.FadeToBlack[0].FullyBlack {
		t.Fatalf("got %+v", e)
	}
}

func TestPacketIdsWrapAt32768(t *testing.T) {
	h := newHarness(t)
	h.handshake(32766)
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 32767}, payload(cmdVer, cmdTop))
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 0}, payload(cmdBlack))
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 1}, payload(cmdInCm))
	h.clk.Advance(ackDelay)
	h.expectAck(1)
	evs := h.events(5)
	if evs[4].Kind != Connected || !evs[4].State.FadeToBlack[0].FullyBlack {
		t.Fatalf("got %+v", evs)
	}
}

func TestBadPacketsAreDropped(t *testing.T) {
	h := newHarness(t)
	h.connect()
	// The length field does not match the packet.
	bad := header{flags: flagAckRequest, session: session, packetID: 2}.packet(payload(cmdBlack))
	bad[1]--
	if _, err := h.sw.conn.WriteToUDP(bad, h.sw.client); err != nil {
		t.Fatal(err)
	}
	h.handled(1)
	// Too short for a header.
	if _, err := h.sw.conn.WriteToUDP([]byte{1, 2, 3}, h.sw.client); err != nil {
		t.Fatal(err)
	}
	h.handled(1)
	// From another address.
	other := newSwitcher(t, "127.0.0.2")
	if _, err := other.conn.WriteToUDP(header{flags: flagAckRequest, session: session, packetID: 2}.packet(payload(cmdBlack)), h.sw.client); err != nil {
		t.Fatal(err)
	}
	h.handled(1)
	h.clk.Advance(ackDelay)
	h.sw.quiet()
	// The good packet 2 is the next event.
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2}, payload(cmdFading))
	if e := h.event(); !e.State.FadeToBlack[0].InTransition {
		t.Fatalf("got %+v", e)
	}
}

func TestBadCommandIsLoggedAndSkipped(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2},
		payload(Command{Name: "FtbS", Data: []byte{0, 1}}, cmdFading))
	select {
	case m := <-h.logs:
		if m != "atem: command FtbS has 2 bytes of data, needs 4" {
			t.Fatalf("log %q", m)
		}
	case <-time.After(guard):
		t.Fatal("no log")
	}
	if e := h.event(); !e.State.FadeToBlack[0].InTransition {
		t.Fatalf("got %+v", e)
	}
}

func TestSendFadeAutoWaitsForTheAck(t *testing.T) {
	h := newHarness(t)
	h.connect()
	errc := h.sendAsync(FadeAuto(0))
	p := h.sw.recv()
	if p.flags != flagAckRequest || p.session != session || p.packetID != 1 {
		t.Fatalf("got %+v", p.header)
	}
	if want := []byte{0, 12, 0, 0, 'F', 't', 'b', 'A', 0, 0, 0, 0}; !bytes.Equal(p.payload, want) {
		t.Fatalf("payload %x", p.payload)
	}
	select {
	case err := <-errc:
		t.Fatalf("Send returned %v before the ack", err)
	default:
	}
	h.deliver(header{flags: flagAckReply, session: session, ackID: 1}, nil)
	if err := waitErr(t, errc); err != nil {
		t.Fatal(err)
	}
	// The next send gets the next id.
	errc = h.sendAsync(FadeAuto(0))
	if p := h.sw.recv(); p.packetID != 2 {
		t.Fatalf("id %d", p.packetID)
	}
	h.deliver(header{flags: flagAckReply, session: session, ackID: 2}, nil)
	if err := waitErr(t, errc); err != nil {
		t.Fatal(err)
	}
}

func TestSendInManyPackets(t *testing.T) {
	h := newHarness(t)
	h.connect()
	big := Command{Name: "Big!", Data: make([]byte, 1000)}
	errc := h.sendAsync(big, big, big)
	ids := []uint16{h.sw.recv().packetID, h.sw.recv().packetID, h.sw.recv().packetID}
	if ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
		t.Fatalf("ids %v", ids)
	}
	h.deliver(header{flags: flagAckReply, session: session, ackID: 2}, nil)
	select {
	case err := <-errc:
		t.Fatalf("Send returned %v before the last ack", err)
	default:
	}
	h.deliver(header{flags: flagAckReply, session: session, ackID: 3}, nil)
	if err := waitErr(t, errc); err != nil {
		t.Fatal(err)
	}
}

func TestSendIsResentWithoutAnAck(t *testing.T) {
	h := newHarness(t)
	h.connect()
	errc := h.sendAsync(FadeAuto(0))
	first := h.sw.recv()
	h.clk.Advance(resendAfter)
	h.sw.quiet()
	h.clk.Advance(resendCheck)
	again := h.sw.recv()
	if !bytes.Equal(again.payload, first.payload) || again.packetID != first.packetID {
		t.Fatalf("resend %+v, want %+v", again, first)
	}
	h.deliver(header{flags: flagAckReply, session: session, ackID: first.packetID}, nil)
	if err := waitErr(t, errc); err != nil {
		t.Fatal(err)
	}
	h.clk.Advance(time.Second)
	h.sw.quiet()
}

func TestSendWithoutAckRestartsAfter11Resends(t *testing.T) {
	h := newHarness(t)
	h.connect()
	errc := h.sendAsync(FadeAuto(0))
	h.sw.recv()
	for range maxResends + 1 {
		h.clk.Advance(resendAfter + resendCheck)
		if p := h.sw.recv(); p.packetID != 1 {
			t.Fatalf("got %+v", p.header)
		}
	}
	h.clk.Advance(resendAfter + resendCheck)
	if err := waitErr(t, errc); !errors.Is(err, ErrConnectionLost) {
		t.Fatalf("got %v", err)
	}
	if e := h.event(); e.Kind != Disconnected || e.State != (State{}) {
		t.Fatalf("got %+v", e)
	}
	if p := h.sw.recv(); !p.isHello() {
		t.Fatalf("want a hello, got %+v", p.header)
	}
}

func TestRetransmitRequest(t *testing.T) {
	h := newHarness(t)
	h.connect()
	a, b := Command{Name: "Cmd1", Data: make([]byte, 1000)}, Command{Name: "Cmd2", Data: make([]byte, 1000)}
	errc := h.sendAsync(a, b)
	p1, p2 := h.sw.recv(), h.sw.recv()
	// The switcher lost packet 1 and asks for it again.
	h.deliver(header{flags: flagRetransmitRequest, session: session, retransmitFrom: 1}, nil)
	r1, r2 := h.sw.recv(), h.sw.recv()
	if r1.packetID != p1.packetID || r2.packetID != p2.packetID || !bytes.Equal(r2.payload, p2.payload) {
		t.Fatalf("resent %d %d", r1.packetID, r2.packetID)
	}
	h.deliver(header{flags: flagAckReply, session: session, ackID: 2}, nil)
	if err := waitErr(t, errc); err != nil {
		t.Fatal(err)
	}
}

func TestRetransmitRequestOfAnUnknownPacketRestarts(t *testing.T) {
	h := newHarness(t)
	h.connect()
	h.deliver(header{flags: flagRetransmitRequest | flagAckRequest, session: session, retransmitFrom: 9, packetID: 2}, payload(cmdBlack))
	if e := h.event(); e.Kind != Disconnected {
		t.Fatalf("got %+v", e)
	}
	// The rest of the packet is for the old session: no command, no ack.
	if p := h.sw.recv(); !p.isHello() {
		t.Fatalf("want a hello, got %+v", p.header)
	}
	h.clk.Advance(ackDelay)
	h.sw.quiet()
}

func TestSilenceRestartsTheSession(t *testing.T) {
	h := newHarness(t)
	h.connect()
	// The switcher sends a keepalive at 1 s.
	h.clk.Advance(time.Second)
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 2}, nil)
	h.clk.Advance(ackDelay)
	h.expectAck(2)
	// 1.5 s after the keepalive, the session restarts. The ticks come
	// each 0.25 s, so the restart comes after 2.25 s and by 2.75 s.
	h.clk.Advance(1250*time.Millisecond - ackDelay)
	h.sw.quiet()
	h.clk.Advance(500 * time.Millisecond)
	if e := h.event(); e.Kind != Disconnected {
		t.Fatalf("got %+v", e)
	}
	h.handshake(0)
	// A new session: the dump comes again, and the send ids start at 1.
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 1}, payload(cmdVer, cmdTop, cmdBlack, cmdInCm))
	evs := h.events(5)
	if evs[4].Kind != Connected || !evs[4].State.FadeToBlack[0].FullyBlack {
		t.Fatalf("got %+v", evs[4])
	}
}

func TestStalledGapRestartsTheSession(t *testing.T) {
	h := newHarness(t)
	h.connect()
	// Packet 2 never comes. The switcher keeps the session alive with
	// later packets, but the client cannot go on.
	// The gap starts at 0.005 s, so the tick at 1.75 s restarts.
	for i := range 7 {
		h.deliver(header{flags: flagAckRequest, session: session, packetID: uint16(3 + i)}, nil)
		h.clk.Advance(250 * time.Millisecond)
	}
	if e := h.event(); e.Kind != Disconnected {
		t.Fatalf("got %+v", e)
	}
	if p := h.sw.recv(); !p.isHello() {
		t.Fatalf("want a hello, got %+v", p.header)
	}
}

func TestReconnectBacksOff(t *testing.T) {
	h := newHarness(t, WithReconnect(time.Second, 8*time.Second))
	h.sw.recv() // the first hello, at 0 s
	var at []int
	for s := 1; s <= 38; s++ {
		h.clk.Advance(time.Second)
		for _, p := range h.sw.drain() {
			if !p.isHello() {
				t.Fatalf("want a hello, got %+v", p.header)
			}
			at = append(at, s)
		}
	}
	// Backoff 1, 2, 4, then 8 s.
	want := []int{1, 3, 7, 15, 23, 31}
	if !equalInts(at, want) {
		t.Fatalf("hellos at %v s, want %v", at, want)
	}
	// The next hello comes at 39 s. A reply resets the backoff.
	h.clk.Advance(time.Second)
	h.handshake(0)
	h.deliver(header{flags: flagAckRequest, session: session, packetID: 1}, payload(cmdVer, cmdInCm))
	h.events(3)
	// Silence from 39 s: the restart comes at 40.5 s, after the ack of the dump.
	h.clk.Advance(1500 * time.Millisecond)
	if e := h.event(); e.Kind != Disconnected {
		t.Fatalf("got %+v", e)
	}
	if ps := h.sw.drain(); len(ps) != 2 || ps[0].flags != flagAckReply || !ps[1].isHello() {
		t.Fatalf("want the ack and a hello, got %+v", ps)
	}
	// The backoff starts again at 1 s: hellos at 41.5 s and 43.5 s.
	for s, want := range []int{1, 0, 1} {
		h.clk.Advance(time.Second)
		if ps := h.sw.drain(); len(ps) != want {
			t.Fatalf("at %d.5 s: %d packets, want %d", 41+s, len(ps), want)
		}
	}
}

func TestEachAttemptUsesANewSocket(t *testing.T) {
	h := newHarness(t)
	h.sw.recv()
	// A late reply to the hello of an older attempt goes to a closed
	// socket, so it cannot start a session.
	old := h.sw.client
	h.clk.Advance(time.Second)
	h.sw.recv()
	if h.sw.client.Port == old.Port {
		t.Fatal("each attempt must use a new socket")
	}
	if _, err := h.sw.conn.WriteToUDP(header{flags: flagNewSessionID, session: 0x1234}.packet(nil), old); err != nil {
		t.Fatal(err)
	}
	h.sw.quiet()
}

func TestSendWithoutSession(t *testing.T) {
	h := newHarness(t)
	h.sw.recv()
	if err := h.c.Send(context.Background(), FadeAuto(0)); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("got %v", err)
	}
}

func TestSendBadCommand(t *testing.T) {
	h := newHarness(t)
	h.connect()
	if err := h.c.Send(context.Background(), Command{Name: "Ftb"}); err == nil {
		t.Fatal("a 3-letter name must fail")
	}
	if err := h.c.Send(context.Background()); err != nil {
		t.Fatalf("no commands gave %v", err)
	}
}

func TestSendContextEnds(t *testing.T) {
	h := newHarness(t)
	h.connect()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- h.c.Send(ctx, FadeAuto(0)) }()
	h.sw.recv()
	cancel()
	if err := waitErr(t, errc); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestCloseEndsEverything(t *testing.T) {
	h := newHarness(t)
	h.connect()
	errc := h.sendAsync(FadeAuto(0))
	h.sw.recv()
	if err := h.c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := waitErr(t, errc); !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v", err)
	}
	if _, ok := <-h.c.Events(); ok {
		t.Fatal("events must close")
	}
	if err := h.c.Send(context.Background(), FadeAuto(0)); !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v", err)
	}
	if h.clk.Pending() != 0 {
		t.Fatalf("%d timers still run", h.clk.Pending())
	}
	if err := h.c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDialContextEndCloses(t *testing.T) {
	sw := newSwitcher(t, "127.0.0.1")
	ctx, cancel := context.WithCancel(context.Background())
	c := Dial(ctx, "127.0.0.1", WithPort(sw.port()), WithClock(fakeClock{clock.NewFake(start)}))
	sw.recv()
	cancel()
	select {
	case _, ok := <-c.Events():
		if ok {
			t.Fatal("no event was expected")
		}
	case <-time.After(guard):
		t.Fatal("events did not close")
	}
	c.Close()
}

func TestSlowReaderDoesNotStopTheSession(t *testing.T) {
	h := newHarness(t)
	h.connect()
	// 200 commands, not read yet; the client still acks.
	for id := uint16(2); id < 202; id++ {
		h.deliver(header{flags: flagAckRequest, session: session, packetID: id}, payload(cmdBlack))
	}
	h.clk.Advance(ackDelay)
	ps := h.sw.drain()
	if len(ps) == 0 || ps[len(ps)-1].ackID != 201 {
		t.Fatalf("acks %+v", ps)
	}
	if evs := h.events(200); evs[199].Command.Name != "FtbS" {
		t.Fatal("events lost")
	}
}

func TestHostNameIsResolved(t *testing.T) {
	sw := newSwitcher(t, "127.0.0.1")
	c := Dial(context.Background(), "localhost", WithPort(sw.port()), WithClock(fakeClock{clock.NewFake(start)}))
	defer c.Close()
	if p := sw.recv(); !p.isHello() {
		t.Fatalf("want a hello, got %+v", p.header)
	}
}
