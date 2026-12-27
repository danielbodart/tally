package atem

import (
	"net"
	"time"
)

// Timings, from atem-connection.
const (
	ackDelay         = 5 * time.Millisecond    // an ack waits this long for more packets
	maxPacketsPerAck = 16                      // or this many packets
	resendCheck      = 10 * time.Millisecond   // how often to look for packets to send again
	resendAfter      = 60 * time.Millisecond   // a packet without an ack goes again after this
	maxResends       = 10                      // a packet goes again at most this many times + 1
	silenceLimit     = 1500 * time.Millisecond // no packet, or a gap, for this long restarts the session: 3 keepalives of 0.52 s
	checkEvery       = 250 * time.Millisecond  // how often the loop checks the silence and the next attempt
	maxOutOfOrder    = 256                     // packets kept that come before a gap is filled
	receiveBuffer    = 1 << 20                 // the socket's receive buffer
	maxBackoffSteps  = 30                      // keeps the backoff maths finite
)

// phase is the state of the session.
type phase int

const (
	// phaseClosed: no hello is out. A restart is in progress.
	phaseClosed phase = iota
	// phaseHelloSent: the hello is out and the client waits for the reply.
	phaseHelloSent
	// phaseEstablished: the switcher replied to the hello.
	phaseEstablished
)

// status is the state of the connection, as the user sees it.
type status int

const (
	statusClosed     status = iota
	statusConnecting        // _ver came: the switcher sends its state
	statusConnected         // InCm came: the state is complete
)

// Messages to the loop.
type (
	packetMsg struct {
		gen  int
		data []byte
		from net.IP
	}
	lookupMsg struct {
		gen int
		ip  net.IP
		err error
	}
	timerMsg struct {
		kind timerKind
		id   uint64
		done chan struct{}
	}
	sendReq struct {
		cmds  []Command
		left  int // packets without an ack
		reply chan error
	}
)

type timerKind int

const (
	timerTick timerKind = iota
	timerAck
	timerResend
)

// sent is a packet that waits for an ack.
type sent struct {
	id       uint16
	packet   []byte
	lastSent time.Time
	resent   int
	req      *sendReq
}

// loop owns the socket and the session. Only its goroutine uses it.
type loop struct {
	c     *Client
	clock Clock

	conn       *net.UDPConn
	gen        int // the socket's generation: a packet of an older socket is dropped
	restartGen int // the restart's generation: an older lookup is dropped
	ip         net.IP

	phase   phase
	status  status
	state   State
	session uint16

	nextID       uint16
	lastRecvID   uint16
	lastRecvAt   time.Time
	outOfOrder   map[uint16][]byte
	stalledSince time.Time // when the first packet waited behind a gap; zero if none
	inFlight     []*sent
	unacked      int

	attempts      int
	nextAttemptAt time.Time

	timerSeq uint64
	timers   [3]struct {
		t  Timer
		id uint64
	}
}

func newLoop(c *Client) *loop {
	return &loop{c: c, clock: c.opts.clock, outOfOrder: map[uint16][]byte{}}
}

func (l *loop) run() {
	defer close(l.c.done)
	l.restart()
	for {
		select {
		case <-l.c.ctx.Done():
			l.stop()
			return
		case m := <-l.c.in:
			l.handle(m)
		}
	}
}

func (l *loop) handle(m any) {
	switch m := m.(type) {
	case packetMsg:
		if m.gen == l.gen {
			l.receive(m.data, m.from)
		}
		l.c.opts.step()
	case lookupMsg:
		if m.gen != l.restartGen {
			return
		}
		if m.err != nil {
			// Keep the last address that worked. Without one, try again later.
			l.c.opts.log("atem: cannot resolve " + l.c.host + ": " + m.err.Error())
		} else {
			l.ip = m.ip
		}
		l.attempt()
	case timerMsg:
		if l.timers[m.kind].id == m.id && l.timers[m.kind].t != nil {
			l.timers[m.kind].t = nil
			l.fire(m.kind)
		}
		close(m.done)
	case *sendReq:
		l.send(m)
	}
}

// stop ends the loop: Close was called.
func (l *loop) stop() {
	l.stopTimers()
	l.closeSocket()
	l.failInFlight(ErrClosed)
}

// restart starts a new session. It drops the old one, then resolves the
// host and sends a hello. The user sees Disconnected if a session was up.
func (l *loop) restart() {
	l.restartGen++
	l.stopTimers()
	l.closeSocket()
	l.phase = phaseClosed
	l.nextID = 1
	l.session = 0
	l.unacked = 0
	l.clearOutOfOrder()
	l.failInFlight(ErrConnectionLost)
	if l.status != statusClosed {
		l.status = statusClosed
		l.state = State{}
		l.emit(Event{Kind: Disconnected})
	}
	if ip := net.ParseIP(l.c.host); ip != nil {
		l.ip = ip
		l.attempt()
		return
	}
	// Resolve the name for each attempt, to see a new address of the
	// switcher. The timers are off until the answer comes.
	gen, host, ctx, in := l.restartGen, l.c.host, l.c.ctx, l.c.in
	go func() {
		m := lookupMsg{gen: gen}
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
		if err != nil {
			m.err = err
		} else {
			m.ip = ips[0]
		}
		select {
		case in <- m:
		case <-ctx.Done():
		}
	}()
}

// attempt opens a socket and sends a hello, with a backoff before the
// next attempt.
func (l *loop) attempt() {
	opts := &l.c.opts
	delay := opts.reconnectMax
	if l.attempts < 63 && opts.reconnectMin<<l.attempts>>l.attempts == opts.reconnectMin {
		delay = min(opts.reconnectMin<<l.attempts, opts.reconnectMax)
	}
	l.attempts = min(l.attempts+1, maxBackoffSteps)
	l.nextAttemptAt = l.clock.Now().Add(delay)
	l.startTimer(timerTick, checkEvery)
	if l.ip != nil {
		l.openSocket()
		l.write([]byte(hello))
	}
	l.phase = phaseHelloSent
}

func (l *loop) openSocket() {
	network := "udp4"
	if l.ip.To4() == nil {
		network = "udp6"
	}
	conn, err := net.ListenUDP(network, nil)
	if err != nil {
		l.c.opts.log("atem: cannot open a socket: " + err.Error())
		return
	}
	_ = conn.SetReadBuffer(receiveBuffer)
	l.gen++
	l.conn = conn
	go read(conn, l.gen, l.c.in, l.c.done)
}

// read sends each packet of the socket to the loop, until the socket
// closes.
func read(conn *net.UDPConn, gen int, in chan<- any, done <-chan struct{}) {
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			// Closed, or broken: the silence check restarts the session.
			return
		}
		m := packetMsg{gen: gen, data: append([]byte(nil), buf[:n]...), from: from.IP}
		select {
		case in <- m:
		case <-done:
			return
		}
	}
}

func (l *loop) closeSocket() {
	if l.conn != nil {
		_ = l.conn.Close()
		l.conn = nil
	}
}

// write sends a packet. An error is dropped, as in atem-connection: the
// resend and the silence check handle a lost packet.
func (l *loop) write(b []byte) {
	if l.conn == nil {
		return
	}
	_, _ = l.conn.WriteToUDP(b, &net.UDPAddr{IP: l.ip, Port: l.c.opts.port})
}

func (l *loop) emit(e Event) {
	select {
	case l.c.evIn <- e:
	case <-l.c.ctx.Done():
	}
}

// receive handles one packet from the socket.
func (l *loop) receive(b []byte, from net.IP) {
	if !from.Equal(l.ip) {
		return
	}
	h, ok := parseHeader(b)
	if !ok || int(h.length) != len(b) {
		return
	}
	l.lastRecvAt = l.clock.Now()
	l.session = h.session

	if h.flags&flagNewSessionID != 0 {
		// A late reply to an older hello comes while a restart is in progress.
		if l.phase == phaseClosed {
			return
		}
		l.phase = phaseEstablished
		l.attempts = 0
		l.lastRecvID = h.packetID
		l.clearOutOfOrder()
		l.sendAck(h.packetID)
		return
	}
	if l.phase == phaseEstablished && h.flags&flagRetransmitRequest != 0 {
		l.resendFrom(h.retransmitFrom)
	}
	// The retransmit request can restart the session. Then the rest of
	// the packet is for the old session.
	if l.phase != phaseEstablished {
		return
	}
	if h.flags&flagAckRequest != 0 && h.packetID < maxPacketID {
		l.receiveInOrder(h.packetID, b[headerSize:])
	}
	if h.flags&flagAckReply != 0 {
		l.acked(h.ackID)
	}
}

// receiveInOrder gives the payloads to the user in the order of their ids.
func (l *loop) receiveInOrder(id uint16, payload []byte) {
	distance := (int(id) - int(l.lastRecvID) + maxPacketID) % maxPacketID
	switch {
	case distance == 1:
		l.lastRecvID = id
		l.deliver(payload)
		drained := 0
		for {
			next := uint16((int(l.lastRecvID) + 1) % maxPacketID)
			p, ok := l.outOfOrder[next]
			if !ok {
				break
			}
			delete(l.outOfOrder, next)
			l.lastRecvID = next
			drained++
			l.deliver(p)
		}
		// Progress: start the stall clock again for the packets behind a new gap.
		l.stalledSince = time.Time{}
		if len(l.outOfOrder) > 0 {
			l.stalledSince = l.clock.Now()
		}
		if drained > 0 {
			// Ack now, so that the switcher stops sending what the client has.
			l.sendAckNow()
		} else {
			l.queueAck()
		}
	case distance > 1 && distance <= maxOutOfOrder:
		if _, ok := l.outOfOrder[id]; !ok {
			if len(l.outOfOrder) == 0 {
				l.stalledSince = l.clock.Now()
			}
			l.outOfOrder[id] = payload
		}
	case covered(l.lastRecvID, id):
		// The switcher sent again a packet that the client has: ack again.
		l.queueAck()
	}
}

// deliver applies the commands of a payload to the state and gives them
// to the user.
func (l *loop) deliver(payload []byte) {
	cmds, err := splitCommands(payload)
	if err != nil {
		l.c.opts.log("atem: " + err.Error())
	}
	for _, cmd := range cmds {
		if cmd.Name == "_ver" {
			l.status = statusConnecting
		}
		if err := l.state.apply(cmd); err != nil {
			l.c.opts.log(err.Error())
			continue
		}
		l.emit(Event{Kind: Received, Command: cmd, State: l.state})
		if cmd.Name == "InCm" {
			l.status = statusConnected
			l.emit(Event{Kind: Connected, State: l.state})
		}
	}
}

func (l *loop) queueAck() {
	l.unacked++
	if l.unacked >= maxPacketsPerAck {
		l.sendAckNow()
	} else if l.timers[timerAck].t == nil {
		l.startTimer(timerAck, ackDelay)
	}
}

func (l *loop) sendAckNow() {
	l.unacked = 0
	l.stopTimer(timerAck)
	l.sendAck(l.lastRecvID)
}

func (l *loop) sendAck(id uint16) {
	l.write(header{flags: flagAckReply, session: l.session, ackID: id}.packet(nil))
}

// acked drops the packets that an ack covers, and replies to the sends
// that have all their packets acked.
func (l *loop) acked(ackID uint16) {
	kept := l.inFlight[:0]
	for _, p := range l.inFlight {
		if !covered(ackID, p.id) {
			kept = append(kept, p)
			continue
		}
		if p.req != nil {
			p.req.left--
			if p.req.left == 0 {
				p.req.reply <- nil
			}
		}
	}
	clear(l.inFlight[len(kept):])
	l.inFlight = kept
	l.armResend()
}

// send puts the commands of a request into packets and sends them.
func (l *loop) send(req *sendReq) {
	if l.phase != phaseEstablished {
		req.reply <- ErrNotConnected
		return
	}
	payloads, err := buildPayloads(req.cmds, maxPacketSize-headerSize)
	if err != nil {
		req.reply <- err
		return
	}
	if len(payloads) == 0 {
		req.reply <- nil
		return
	}
	req.left = len(payloads)
	first := len(l.inFlight)
	for _, p := range payloads {
		id := l.nextID
		l.nextID = uint16((int(l.nextID) + 1) % maxPacketID)
		packet := header{flags: flagAckRequest, session: l.session, packetID: id}.packet(p)
		l.inFlight = append(l.inFlight, &sent{id: id, packet: packet, lastSent: l.clock.Now(), req: req})
	}
	// Start the timer before the packets go, so that a fake clock sees it
	// when the switcher sees the packets.
	l.armResend()
	for _, p := range l.inFlight[first:] {
		l.write(p.packet)
	}
}

// resendFrom sends again the packet with the id and those after it. If
// the packet is not in flight, the session cannot go on: restart.
func (l *loop) resendFrom(from uint16) {
	// The switcher asks for 32768 when it wants 0.
	from = uint16(int(from) % maxPacketID)
	start := -1
	for i, p := range l.inFlight {
		if p.id == from {
			start = i
			break
		}
	}
	if start < 0 {
		l.restart()
		return
	}
	now := l.clock.Now()
	for _, p := range l.inFlight[start:] {
		if p.id == from || !covered(from, p.id) {
			p.lastSent = now
			p.resent++
			l.write(p.packet)
		}
	}
}

func (l *loop) failInFlight(err error) {
	for _, p := range l.inFlight {
		if p.req != nil && p.req.left > 0 {
			p.req.left = 0
			p.req.reply <- err
		}
	}
	clear(l.inFlight)
	l.inFlight = l.inFlight[:0]
}

func (l *loop) clearOutOfOrder() {
	clear(l.outOfOrder)
	l.stalledSince = time.Time{}
}

// armResend runs the resend check while packets wait for an ack.
func (l *loop) armResend() {
	if len(l.inFlight) == 0 {
		l.stopTimer(timerResend)
		return
	}
	if l.timers[timerResend].t == nil {
		l.startTimer(timerResend, resendCheck)
	}
}

func (l *loop) fire(kind timerKind) {
	now := l.clock.Now()
	switch kind {
	case timerAck:
		l.unacked = 0
		l.sendAck(l.lastRecvID)
	case timerResend:
		if len(l.inFlight) == 0 {
			return
		}
		l.armResend()
		for _, p := range l.inFlight {
			if !p.lastSent.Add(resendAfter).Before(now) {
				continue
			}
			if p.resent <= maxResends && covered(l.nextID, p.id) {
				l.resendFrom(p.id)
			} else {
				// A packet got no ack: restart so that the session does not stick.
				l.restart()
			}
			return
		}
	case timerTick:
		l.startTimer(timerTick, checkEvery)
		if l.phase != phaseEstablished {
			if now.Before(l.nextAttemptAt) {
				return
			}
			l.restart()
			return
		}
		heard := l.lastRecvAt.Add(silenceLimit).After(now)
		stalled := !l.stalledSince.IsZero() && !l.stalledSince.Add(silenceLimit).After(now)
		if heard && !stalled {
			return
		}
		l.restart()
	}
}

// startTimer starts a timer of a kind, in place of the one before. The
// timer's function waits until the loop has handled it, so a fake clock
// sees the timers that the loop starts in turn.
func (l *loop) startTimer(kind timerKind, d time.Duration) {
	l.stopTimer(kind)
	l.timerSeq++
	id := l.timerSeq
	in, done := l.c.in, l.c.done
	l.timers[kind].id = id
	l.timers[kind].t = l.clock.AfterFunc(d, func() {
		m := timerMsg{kind: kind, id: id, done: make(chan struct{})}
		select {
		case in <- m:
		case <-done:
			return
		}
		select {
		case <-m.done:
		case <-done:
		}
	})
}

func (l *loop) stopTimer(kind timerKind) {
	if t := l.timers[kind].t; t != nil {
		t.Stop()
		l.timers[kind].t = nil
	}
}

func (l *loop) stopTimers() {
	for k := range l.timers {
		l.stopTimer(timerKind(k))
	}
}
