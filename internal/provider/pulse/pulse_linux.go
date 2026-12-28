// Package pulse speaks to PulseAudio (or PipeWire's pulse server), with
// github.com/jfreymuth/pulse. Events tells of audio device events: it
// counts sink, source, server and card events, not streams or clients:
// the events that the TS took from `pactl subscribe` with the filter
// /\bon (sink|source|server|card)\b(?!-)/. Mute sets the mute of the
// default input. Recorders tells when a program records.
package pulse

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jfreymuth/pulse/proto"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

// Events is the AudioEvents of the user's sound server.
type Events struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the waits between connects. Nil is the system clock.
	Clock clock.Clock

	// dial connects; nil is the real server. Tests change it.
	dial func(ctx context.Context) (*session, error)
}

// session is one connection to the server. changed gets a value for
// each event that counts (values merge); lost closes when the
// connection ends.
type session struct {
	changed chan struct{}
	lost    chan struct{}
	close   func()
}

func newSession(close func()) *session {
	return &session{changed: make(chan struct{}, 1), lost: make(chan struct{}), close: close}
}

func (s *session) event(e proto.SubscriptionEventType) {
	if Counts(e) {
		select {
		case s.changed <- struct{}{}:
		default:
		}
	}
}

// Counts tells if an event is one that the audio trigger counts: any
// new, change or remove of a sink, a source, the server or a card.
func Counts(e proto.SubscriptionEventType) bool {
	switch e.GetFacility() {
	case proto.EventSink, proto.EventSource, proto.EventServer, proto.EventCard:
		return true
	}
	return false
}

// mask is the events that the session asks for.
const mask = proto.SubscriptionMaskSink | proto.SubscriptionMaskSource |
	proto.SubscriptionMaskServer | proto.SubscriptionMaskCard

// Changes connects, and connects again when the server goes, after 1 s,
// doubling to 30 s. It sends one value at each connect, and one for
// each event that counts. Values that the reader did not take yet merge
// into one. The channel closes when ctx ends.
func (e Events) Changes(ctx context.Context) <-chan struct{} {
	out := make(chan struct{}, 1)
	log := e.Log
	if log == nil {
		log = func(string) {}
	}
	clk := e.Clock
	if clk == nil {
		clk = clock.Real()
	}
	dial := e.dial
	if dial == nil {
		dial = connect
	}
	signal := func() {
		select {
		case out <- struct{}{}:
		default:
		}
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			s, err := dial(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return false
				}
				log("pulse: cannot connect: " + err.Error())
				return true
			}
			if follow(ctx, s, signal) {
				log("pulse: the sound server went; connecting again")
				return true
			}
			return false
		})
	}()
	return out
}

// follow sends the events of a session until it ends. It is true when
// the server went, and false when ctx ended.
func follow(ctx context.Context, s *session, signal func()) bool {
	defer s.close()
	// Whatever changed while there was no connection.
	signal()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-s.lost:
			return true
		case <-s.changed:
			signal()
		}
	}
}

// requestTimeout limits each protocol request to the server, as
// jfreymuth/pulse does. The server answers them at once.
const requestTimeout = 5 * time.Second

// connect opens a session with the user's server: it authenticates,
// names the client and subscribes.
func connect(ctx context.Context) (*session, error) {
	s := newSession(nil)
	var once sync.Once
	lost := func() { once.Do(func() { close(s.lost) }) }
	c, conn, err := open(ctx, func(msg any) {
		switch msg := msg.(type) {
		case *proto.SubscribeEvent:
			s.event(msg.Event)
		case *proto.ConnectionClosed:
			lost()
		}
	}, lost)
	if err != nil {
		return nil, err
	}
	s.close = func() { conn.Close() }
	if err := c.Request(&proto.Subscribe{Mask: mask}, nil); err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

// open connects to the user's server, authenticates and names the
// client. callback gets the messages that the server sends by itself,
// and lost is called when a read of the connection fails.
func open(ctx context.Context, callback func(any), lost func()) (*proto.Client, net.Conn, error) {
	network, addr, err := server()
	if err != nil {
		return nil, nil, err
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, nil, err
	}
	c := &proto.Client{}
	c.SetTimeout(requestTimeout)
	c.Callback = callback
	c.Open(&watched{Conn: conn, lost: lost})
	fail := func(err error) (*proto.Client, net.Conn, error) {
		conn.Close()
		return nil, nil, err
	}
	cookie, err := readCookie()
	if err != nil {
		return fail(err)
	}
	var auth proto.AuthReply
	if err := c.Request(&proto.Auth{Version: c.Version(), Cookie: cookie}, &auth); err != nil {
		return fail(err)
	}
	c.SetVersion(auth.Version)
	name := proto.PropList{"application.name": proto.PropListString("tally")}
	if err := c.Request(&proto.SetClientName{Props: name}, &proto.SetClientNameReply{}); err != nil {
		return fail(err)
	}
	return c, conn, nil
}

// DefaultSource is the name that the server reads as its default input.
const DefaultSource = "@DEFAULT_SOURCE@"

// Mute is the SourceMute of the user's server. Each call opens its own
// connection: the calls are rare. The zero Mute is ready to use.
type Mute struct{}

// SetSourceMute mutes or unmutes the default input of the server.
func (Mute) SetSourceMute(ctx context.Context, muted bool) error {
	c, conn, err := open(ctx, func(any) {}, func() {})
	if err != nil {
		return err
	}
	defer conn.Close()
	return c.Request(&proto.SetSourceMute{SourceIndex: proto.Undefined, SourceName: DefaultSource, Mute: muted}, nil)
}

// watched tells when a read of the connection fails. jfreymuth/pulse
// tells only of an end of file.
type watched struct {
	net.Conn
	lost func()
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.Conn.Read(p)
	if err != nil {
		w.lost()
	}
	return n, err
}

// server gives the address of the sound server: the first entry of
// PULSE_SERVER, or $XDG_RUNTIME_DIR/pulse/native.
func server() (network, addr string, err error) {
	s, ok := os.LookupEnv("PULSE_SERVER")
	if !ok {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			return "", "", errors.New("XDG_RUNTIME_DIR is not set")
		}
		return "unix", filepath.Join(dir, "pulse", "native"), nil
	}
	return parseServer(s)
}

// parseServer reads the first entry of a server string, as in
// PulseAudio's ServerStrings documentation. A "{machine}" prefix is
// ignored.
func parseServer(s string) (network, addr string, err error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", "", errors.New("PULSE_SERVER is empty")
	}
	f := fields[0]
	if strings.HasPrefix(f, "{") {
		if end := strings.IndexByte(f, '}'); end >= 0 {
			f = f[end+1:]
		}
	}
	switch {
	case f == "":
		return "", "", errors.New("PULSE_SERVER has no address")
	case strings.HasPrefix(f, "/"):
		return "unix", f, nil
	case strings.HasPrefix(f, "unix:"):
		return "unix", f[len("unix:"):], nil
	case strings.HasPrefix(f, "tcp4:"):
		return "tcp4", withPort(f[len("tcp4:"):]), nil
	case strings.HasPrefix(f, "tcp6:"):
		return "tcp6", withPort(f[len("tcp6:"):]), nil
	case strings.HasPrefix(f, "tcp:"):
		return "tcp", withPort(f[len("tcp:"):]), nil
	}
	return "tcp", withPort(f), nil
}

func withPort(hostport string) string {
	if _, _, err := net.SplitHostPort(hostport); err == nil {
		return hostport
	}
	return net.JoinHostPort(strings.Trim(hostport, "[]"), "4713")
}

// readCookie reads the auth cookie of the user's server.
func readCookie() ([]byte, error) { return readCookieFrom(cookiePaths(os.LookupEnv)) }

// cookiePaths gives the files that can hold the cookie, in the order of
// libpulse: $PULSE_COOKIE only, if it is set. Else
// $XDG_CONFIG_HOME/pulse/cookie (if it is set and not empty),
// ~/.config/pulse/cookie and ~/.pulse-cookie.
func cookiePaths(lookup func(string) (string, bool)) []string {
	if path, ok := lookup("PULSE_COOKIE"); ok {
		return []string{path}
	}
	var paths []string
	if dir, _ := lookup("XDG_CONFIG_HOME"); dir != "" {
		paths = append(paths, filepath.Join(dir, "pulse", "cookie"))
	}
	home, _ := lookup("HOME")
	return append(paths, filepath.Join(home, ".config", "pulse", "cookie"), filepath.Join(home, ".pulse-cookie"))
}

// readCookieFrom reads the first of the files that is there. With none,
// 256 zero bytes do: the local server takes any cookie.
func readCookieFrom(paths []string) ([]byte, error) {
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		return b, err
	}
	return make([]byte, 256), nil
}

var (
	_ provider.AudioEvents = Events{}
	_ provider.SourceMute  = Mute{}
)
