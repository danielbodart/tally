// Package atem is a client of the Blackmagic ATEM switcher protocol (UDP
// port 9910), with the Go standard library only. It is written so that
// it can become a library of its own: no package state, no init work, a
// small API. Version 0 has the session layer, a small state and the fade
// to black commands that tally uses.
//
// The reference is atem-connection 3.11.1 (MIT): its socket, packet
// builder and fade to black commands. The client keeps its timings: acks
// after 5 ms or 16 packets, a resend after 60 ms (at most 11 times), a
// restart after 5 s of silence, and an attempt to connect each 1 s, as
// atem-connection does.
package atem

import (
	"context"
	"errors"
	"time"
)

// Port is the switcher's UDP port.
const Port = 9910

// Errors of Send.
var (
	// ErrNotConnected tells that there is no session with the switcher.
	ErrNotConnected = errors.New("atem: not connected")
	// ErrConnectionLost tells that the session ended before the switcher
	// acknowledged the commands.
	ErrConnectionLost = errors.New("atem: connection lost before the command was acknowledged")
	// ErrClosed tells that the client is closed.
	ErrClosed = errors.New("atem: client is closed")
)

// Command is one protocol command: a 4-letter name and its data.
type Command struct {
	Name string
	Data []byte
}

// EventKind tells what happened.
type EventKind int

const (
	// Connected comes after the switcher sent its whole state (InCm).
	Connected EventKind = iota
	// Disconnected comes when a session ends. The client then connects
	// again by itself.
	Disconnected
	// Received is a command from the switcher.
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

// Event is a change of the connection, or a command from the switcher.
// State is the switcher's state after the event: a copy, so the receiver
// can keep it.
type Event struct {
	Kind    EventKind
	Command Command
	State   State
}

// Clock tells the time and starts timers. Tests give a fake clock.
type Clock interface {
	Now() time.Time
	// AfterFunc calls f once, in its own goroutine, after d.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is a timer that Clock.AfterFunc started.
type Timer interface {
	// Stop stops the timer. It is false if the timer already fired or stopped.
	Stop() bool
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// Option changes a Client.
type Option func(*options)

type options struct {
	port                       int
	reconnectMin, reconnectMax time.Duration
	clock                      Clock
	log                        func(string)
	// step is for the tests: the loop calls it after it handles a packet.
	step func()
}

// WithPort sets the switcher's UDP port. The default is Port.
func WithPort(port int) Option { return func(o *options) { o.port = port } }

// WithReconnect sets the backoff between attempts to connect: it starts
// at min and doubles up to max. The client also checks the connection
// each min. The defaults are 1 s and 1 s: a hello is one small packet,
// so a fixed 1 s retry finds a switcher soon after it starts up.
func WithReconnect(min, max time.Duration) Option {
	return func(o *options) { o.reconnectMin, o.reconnectMax = min, max }
}

// WithClock sets the clock. The default is the system clock.
func WithClock(c Clock) Option { return func(o *options) { o.clock = c } }

// WithLog sets a function for errors in the data from the switcher, such
// as a command that is too short. The default drops them.
func WithLog(log func(msg string)) Option { return func(o *options) { o.log = log } }

// Client is a connection to one switcher. It connects and connects again
// by itself. One goroutine owns the socket and all session state.
type Client struct {
	host   string
	opts   options
	ctx    context.Context
	cancel context.CancelFunc

	in     chan any   // to the loop
	evIn   chan Event // from the loop to the pump
	events chan Event // from the pump to the user

	done     chan struct{} // closes when the loop stops
	pumpDone chan struct{} // closes when the pump stops
}

// Dial starts a client for a host: a name or an IP address. It returns
// at once. The client stops when ctx ends or Close is called.
func Dial(ctx context.Context, host string, opts ...Option) *Client {
	o := options{
		port:         Port,
		reconnectMin: time.Second,
		reconnectMax: time.Second,
		clock:        systemClock{},
		log:          func(string) {},
		step:         func() {},
	}
	for _, opt := range opts {
		opt(&o)
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &Client{
		host:     host,
		opts:     o,
		ctx:      ctx,
		cancel:   cancel,
		in:       make(chan any, 64),
		evIn:     make(chan Event),
		events:   make(chan Event),
		done:     make(chan struct{}),
		pumpDone: make(chan struct{}),
	}
	go c.pump()
	go newLoop(c).run()
	return c
}

// Events gives the events in order. The queue has no limit, so a slow
// reader does not stop the session. The channel closes after Close.
func (c *Client) Events() <-chan Event { return c.events }

// Send sends commands and waits until the switcher acknowledges all of
// them. It fails with ErrNotConnected when there is no session, with
// ErrConnectionLost when the session ends first, and with ErrClosed after
// Close. When ctx ends first, it gives ctx.Err(); the switcher can still
// get the commands.
func (c *Client) Send(ctx context.Context, cmds ...Command) error {
	req := &sendReq{cmds: cmds, reply: make(chan error, 1)}
	select {
	case c.in <- req:
	case <-c.done:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-req.reply:
		return err
	case <-c.done:
		// The loop replies before it stops, if it took the request.
		select {
		case err := <-req.reply:
			return err
		default:
			return ErrClosed
		}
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

// pump moves events from the loop to the user through a queue without a
// limit, so that the loop never waits for the user.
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
