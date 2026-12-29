// Package denon is a client of the telnet protocol of Denon and Marantz
// AV receivers (TCP port 23), with the Go standard library only. It has
// no package state, no init work and a small API. It was tested on a
// Denon AVR-X2300W (docs/av-control.md, "Denon AVR-X2300W").
//
// The protocol sends lines of plain text. A command ends with CR, and
// so does each line from the receiver. The receiver sends the same lines
// as a reply to a query and as a push event when its state changes. The
// client parses each line (see Parse) and keeps a State.
//
// The receiver accepts one telnet client only. While another client has
// the connection, the receiver refuses or drops the new one. The client
// then reports that it is not connected, and tries again with the
// backoff of package retry: 1 s, then twice the last wait, up to 30 s.
//
// The client keeps these times:
//   - Gap between two commands. The Denon protocol documents give a
//     minimum of 50 ms. The denonavr library sends no more than one
//     command each 100 ms. The client uses 100 ms.
//   - PowerOnGap after PWON. The AVR-X protocol document says: send the
//     next command 1 s after a power on command.
//   - Quiet: when nothing arrives for 30 s, the client sends "PW?". When
//     nothing arrives for 60 s, it connects again. These are the times
//     of denonavr.
package denon

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/retry"
)

// Port is the receiver's telnet port.
const Port = 23

// The times of the protocol. See the package doc.
const (
	Gap        = 100 * time.Millisecond
	PowerOnGap = time.Second
	QuietPoll  = 30 * time.Second
	QuietLimit = 60 * time.Second
)

// Queries gives the queries that the client sends after each connect:
// the power, the input, the volume, the mute, the sound mode, the names
// of the inputs and the inputs in use.
func Queries() []string {
	return []string{"PW?", "SI?", "MV?", "MU?", "MS?", "SSFUN ?", "SSSOD ?"}
}

// noReply is the log text of a connection that ended before the
// receiver sent a line.
const noReply = "the connection ended with no reply"

// Errors of Send.
var (
	// ErrNotConnected tells that the client has no connection to the
	// receiver.
	ErrNotConnected = errors.New("denon: not connected")
	// ErrConnectionLost tells that the connection ended before the
	// client sent the command.
	ErrConnectionLost = errors.New("denon: connection lost before the command was sent")
	// ErrClosed tells that the client is closed.
	ErrClosed = errors.New("denon: client is closed")
)

// EventKind tells what happened.
type EventKind int

const (
	// Connected comes when the receiver sent its first line on a new
	// connection: so a receiver that takes the connection and then
	// drops it, because another client has it, never shows as
	// connected. The state fills as the replies to the queries come.
	Connected EventKind = iota
	// Disconnected comes when a connection ends after Connected. The
	// client then connects again by itself.
	Disconnected
	// Received is a line from the receiver.
	Received
)

func (k EventKind) String() string {
	switch k {
	case Connected:
		return "connected"
	case Disconnected:
		return "disconnected"
	case Received:
		return "received"
	}
	return "unknown"
}

// Event is a change of the connection, or a line from the receiver.
// State is the state after the event: a copy, so the receiver of the
// event can keep it.
type Event struct {
	Kind EventKind
	// Line is the line from the receiver, without its CR, and Message
	// is its parse. Only Received has them.
	Line    string
	Message Message
	// Err is why a connection ended or a connect failed. Only
	// Disconnected has it.
	Err   error
	State State
}

// Option changes a Client.
type Option func(*options)

type options struct {
	port              int
	gap, powerOnGap   time.Duration
	quietPoll, quietL time.Duration
	clock             clock.Clock
	log               func(string)
}

// WithPort sets the receiver's TCP port. The default is Port.
func WithPort(port int) Option { return func(o *options) { o.port = port } }

// WithGap sets the gap between two commands, and the gap after PWON.
// The defaults are Gap and PowerOnGap.
func WithGap(gap, powerOn time.Duration) Option {
	return func(o *options) { o.gap, o.powerOnGap = gap, powerOn }
}

// WithClock sets the clock of the gaps, the quiet times and the
// backoff. The default is the system clock.
func WithClock(c clock.Clock) Option { return func(o *options) { o.clock = c } }

// WithLog sets a function for the log lines of the client: a connect
// that failed, or a connection that ended. The default drops them.
func WithLog(log func(msg string)) Option { return func(o *options) { o.log = log } }

// Client is the connection to one receiver. It connects, and connects
// again with backoff, by itself.
type Client struct {
	host   string
	opts   options
	ctx    context.Context
	cancel context.CancelFunc

	// failed is the last failure of a connect, for the log: the log
	// gives a failure once, until a connect works. Only run uses it.
	failed string

	mu        sync.Mutex
	connected bool
	queue     []*request
	wake      chan struct{} // a request is in the queue

	evIn   chan Event // from the session to the pump
	events chan Event // from the pump to the user

	done     chan struct{} // closes when the session loop stops
	pumpDone chan struct{} // closes when the pump stops
}

// request is one command that waits to go out.
type request struct {
	ctx   context.Context
	cmd   string
	reply chan error // nil for the queries of the client
}

// Dial starts a client for a host: a name or an IP address. It returns
// at once. The client stops when ctx ends or Close is called.
func Dial(ctx context.Context, host string, opts ...Option) *Client {
	o := options{
		port: Port, gap: Gap, powerOnGap: PowerOnGap, quietPoll: QuietPoll, quietL: QuietLimit,
		clock: clock.Real(), log: func(string) {},
	}
	for _, opt := range opts {
		opt(&o)
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &Client{
		host: host, opts: o, ctx: ctx, cancel: cancel,
		wake:   make(chan struct{}, 1),
		evIn:   make(chan Event),
		events: make(chan Event),
		done:   make(chan struct{}), pumpDone: make(chan struct{}),
	}
	go c.pump()
	go c.run()
	return c
}

// Events gives the events in order. The queue has no limit, so a slow
// reader does not stop the connection. The channel closes after Close.
func (c *Client) Events() <-chan Event { return c.events }

// Send sends one command, for example "PWON" or "SIGAME", without its
// CR. It waits until the command is written: after the commands before
// it, and after the gap. It does not wait for a reply: the reply comes
// as an event. It fails with ErrNotConnected when the client has no
// connection, with ErrConnectionLost when the connection ends first,
// and with ErrClosed after Close. When ctx ends first, it gives
// ctx.Err(), and the command does not go out.
func (c *Client) Send(ctx context.Context, cmd string) error {
	if strings.ContainsAny(cmd, "\r\n") {
		return errors.New("denon: a command has no CR or LF: " + strconv.Quote(cmd))
	}
	if cmd == "" {
		return errors.New("denon: an empty command")
	}
	req := &request{ctx: ctx, cmd: cmd, reply: make(chan error, 1)}
	c.mu.Lock()
	switch {
	case c.ctx.Err() != nil:
		c.mu.Unlock()
		return ErrClosed
	case !c.connected:
		c.mu.Unlock()
		return ErrNotConnected
	}
	c.queue = append(c.queue, req)
	c.mu.Unlock()
	c.poke()
	select {
	case err := <-req.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close disconnects. It waits until the client's goroutines stop. Events
// that were not read are dropped.
func (c *Client) Close() error {
	c.cancel()
	<-c.done
	<-c.pumpDone
	return nil
}

func (c *Client) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// pump moves events from the session to the user through a queue
// without a limit, so that the session never waits for the user.
func (c *Client) pump() {
	defer close(c.pumpDone)
	defer close(c.events)
	var queue []Event
	for {
		var out chan<- Event
		var head Event
		if len(queue) > 0 {
			out, head = c.events, queue[0]
		}
		select {
		case e := <-c.evIn:
			queue = append(queue, e)
		case out <- head:
			queue[0] = Event{}
			queue = queue[1:]
		case <-c.done:
			return
		}
	}
}

func (c *Client) emit(e Event) {
	select {
	case c.evIn <- e:
	case <-c.ctx.Done():
	}
}

// run connects again after each end of a connection, with backoff.
func (c *Client) run() {
	defer close(c.done)
	retry.Loop(c.ctx, c.opts.clock, func() bool {
		c.session()
		return true
	})
	c.end(ErrClosed)
}

// end marks the client as not connected and fails the commands that
// wait.
func (c *Client) end(err error) {
	c.mu.Lock()
	c.connected = false
	queue := c.queue
	c.queue = nil
	c.mu.Unlock()
	for _, r := range queue {
		if r.reply != nil {
			r.reply <- err
		}
	}
}

// take gives the next request, or nil.
func (c *Client) take() *request {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) == 0 {
		return nil
	}
	r := c.queue[0]
	c.queue[0] = nil
	c.queue = c.queue[1:]
	return r
}

// The messages of a session to its loop.
type (
	lineMsg  string
	readEnd  struct{ err error }
	timerMsg struct {
		kind int
		gen  uint64
	}
)

const (
	timerGap = iota
	timerQuiet
)

// session is one connection: from the connect to its end.
func (c *Client) session() {
	addr := net.JoinHostPort(c.host, strconv.Itoa(c.opts.port))
	var d net.Dialer
	conn, err := d.DialContext(c.ctx, "tcp", addr)
	if err != nil {
		if msg := err.Error(); c.ctx.Err() == nil && msg != c.failed {
			c.failed = msg
			c.opts.log("denon " + c.host + ": cannot connect: " + msg)
		}
		return
	}
	s := &session{c: c, conn: conn, in: make(chan any), stop: make(chan struct{})}
	s.run()
}

// session is the state of one connection. Only its loop uses it.
type session struct {
	c    *Client
	conn net.Conn
	in   chan any      // from the reader and the timers
	stop chan struct{} // closes when the loop ends

	state  State
	nextAt time.Time // the earliest time of the next write
	// gapGen and quietGen drop the fires of old timers.
	gapGen, quietGen uint64
	gapTimer         clock.Timer
	quietTimer       clock.Timer
	// polled tells that the quiet poll went out: the next quiet time
	// ends the connection.
	polled bool
}

func (s *session) run() {
	c := s.c
	clk := c.opts.clock
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.read()
	}()
	stopClose := context.AfterFunc(c.ctx, func() { _ = s.conn.Close() })
	defer func() {
		stopClose()
		_ = s.conn.Close()
		close(s.stop)
		wg.Wait()
		for _, t := range []clock.Timer{s.gapTimer, s.quietTimer} {
			if t != nil {
				t.Stop()
			}
		}
	}()

	c.mu.Lock()
	c.connected = true
	for _, q := range Queries() {
		c.queue = append(c.queue, &request{ctx: c.ctx, cmd: q})
	}
	c.mu.Unlock()
	s.armQuiet()

	var why error
	for why == nil {
		why = s.write(clk.Now())
		if why != nil {
			break
		}
		select {
		case <-c.ctx.Done():
			why = ErrClosed
		case <-c.wake:
		case m := <-s.in:
			switch m := m.(type) {
			case lineMsg:
				s.receive(string(m))
			case readEnd:
				why = m.err
				if why == nil {
					why = errors.New("the receiver closed the connection")
				}
			case timerMsg:
				why = s.fire(m)
			}
		}
	}
	c.end(ErrConnectionLost)
	switch {
	case c.ctx.Err() != nil:
	case s.state.Connected:
		c.opts.log("denon " + c.host + ": disconnected: " + why.Error())
		c.emit(Event{Kind: Disconnected, Err: why})
	case c.failed != noReply:
		// The receiver took the connection but sent nothing: another
		// client can have it. The error names a local port, so the log
		// compares the fixed text.
		c.failed = noReply
		c.opts.log("denon " + c.host + ": " + noReply + " (" + why.Error() + "): another telnet client can have the receiver")
	}
}

// read sends each line to the loop, then the end of the connection.
func (s *session) read() {
	sc := bufio.NewScanner(s.conn)
	sc.Split(splitCR)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		select {
		case s.in <- lineMsg(line):
		case <-s.stop:
			return
		}
	}
	select {
	case s.in <- readEnd{err: sc.Err()}:
	case <-s.stop:
	}
}

// splitCR splits at CR or LF. The receiver ends each line with CR only.
func splitCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func (s *session) receive(line string) {
	s.polled = false
	s.armQuiet()
	if !s.state.Connected {
		s.state.Connected = true
		s.c.failed = ""
		s.c.opts.log("denon " + s.c.host + ": connected")
		s.c.emit(Event{Kind: Connected, State: s.state.Clone()})
	}
	m := Parse(line)
	s.state.Apply(m)
	s.c.emit(Event{Kind: Received, Line: line, Message: m, State: s.state.Clone()})
}

// write writes the requests that are due. It waits for the gap with a
// timer, not in place.
func (s *session) write(now time.Time) error {
	c := s.c
	for {
		if now.Before(s.nextAt) {
			s.armGap(s.nextAt.Sub(now))
			return nil
		}
		r := c.take()
		if r == nil {
			return nil
		}
		if err := r.ctx.Err(); err != nil {
			if r.reply != nil {
				r.reply <- err
			}
			continue
		}
		_, err := s.conn.Write([]byte(r.cmd + "\r"))
		if err != nil {
			if r.reply != nil {
				r.reply <- ErrConnectionLost
			}
			return err
		}
		if r.reply != nil {
			r.reply <- nil
		}
		gap := c.opts.gap
		if r.cmd == "PWON" || r.cmd == "ZMON" {
			gap = c.opts.powerOnGap
		}
		now = c.opts.clock.Now()
		s.nextAt = now.Add(gap)
	}
}

func (s *session) armGap(d time.Duration) {
	if s.gapTimer != nil {
		return
	}
	s.gapGen++
	gen := s.gapGen
	s.gapTimer = s.c.opts.clock.AfterFunc(d, func() { s.post(timerMsg{kind: timerGap, gen: gen}) })
}

// armQuiet starts the quiet time again, from now.
func (s *session) armQuiet() {
	if s.quietTimer != nil {
		s.quietTimer.Stop()
	}
	s.quietGen++
	gen := s.quietGen
	d := s.c.opts.quietPoll
	if s.polled {
		d = s.c.opts.quietL - s.c.opts.quietPoll
	}
	s.quietTimer = s.c.opts.clock.AfterFunc(d, func() { s.post(timerMsg{kind: timerQuiet, gen: gen}) })
}

func (s *session) post(m timerMsg) {
	select {
	case s.in <- m:
	case <-s.stop:
	}
}

// fire takes the fire of a timer. It gives an error when the
// connection must end.
func (s *session) fire(m timerMsg) error {
	switch m.kind {
	case timerGap:
		if m.gen == s.gapGen {
			s.gapTimer = nil
		}
	case timerQuiet:
		if m.gen != s.quietGen {
			return nil
		}
		s.quietTimer = nil
		if s.polled {
			return errors.New("no line from the receiver for " + s.c.opts.quietL.String())
		}
		s.polled = true
		c := s.c
		c.mu.Lock()
		c.queue = append(c.queue, &request{ctx: c.ctx, cmd: "PW?"})
		c.mu.Unlock()
		s.armQuiet()
	}
	return nil
}
