package pulse

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jfreymuth/pulse/proto"

	"github.com/danielbodart/tally/internal/clock"
)

func TestCounts(t *testing.T) {
	// The facilities as pactl subscribe names them, and if the TS filter
	// took the line "Event 'change' on <name> #3".
	facilities := []struct {
		f    proto.SubscriptionEventType
		name string
		want bool
	}{
		{proto.EventSink, "sink", true},
		{proto.EventSource, "source", true},
		{proto.EventSinkSinkInput, "sink-input", false},
		{proto.EventSinkSourceOutput, "source-output", false},
		{proto.EventModule, "module", false},
		{proto.EventClient, "client", false},
		{proto.EventSampleCache, "sample-cache", false},
		{proto.EventServer, "server", true},
		{proto.EventAutoload, "autoload", false},
		{proto.EventCard, "card", true},
	}
	for _, f := range facilities {
		for _, kind := range []proto.SubscriptionEventType{proto.EventNew, proto.EventChange, proto.EventRemove} {
			if got := Counts(f.f | kind); got != f.want {
				t.Errorf("%s %s: %v, want %v", kind.String(), f.name, got, f.want)
			}
		}
	}
}

func TestParseServer(t *testing.T) {
	cases := []struct{ in, network, addr string }{
		{"/run/user/1000/pulse/native", "unix", "/run/user/1000/pulse/native"},
		{"unix:/tmp/p", "unix", "/tmp/p"},
		{"{abc}unix:/tmp/p tcp:x", "unix", "/tmp/p"},
		{"tcp:host", "tcp", "host:4713"},
		{"tcp:host:1234", "tcp", "host:1234"},
		{"tcp4:127.0.0.1", "tcp4", "127.0.0.1:4713"},
		{"tcp6:[::1]:99", "tcp6", "[::1]:99"},
		{"tcp6:[::1]", "tcp6", "[::1]:4713"},
		{"gurki", "tcp", "gurki:4713"},
	}
	for _, c := range cases {
		n, a, err := parseServer(c.in)
		if err != nil || n != c.network || a != c.addr {
			t.Errorf("parseServer(%q) = %q %q %v, want %q %q", c.in, n, a, err, c.network, c.addr)
		}
	}
	for _, bad := range []string{"", "  ", "{x}"} {
		if _, _, err := parseServer(bad); err == nil {
			t.Errorf("parseServer(%q) has no error", bad)
		}
	}
}

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// dialer is a fake server: each dial gives the next result.
type dialer struct {
	mu       sync.Mutex
	sessions []*session
	errs     []error
	closed   []bool
}

func (d *dialer) dial(ctx context.Context) (*session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(d.sessions)
	if n < len(d.errs) && d.errs[n] != nil {
		d.sessions = append(d.sessions, nil)
		d.closed = append(d.closed, false)
		return nil, d.errs[n]
	}
	s := newSession(func() {
		d.mu.Lock()
		d.closed[n] = true
		d.mu.Unlock()
	})
	d.sessions = append(d.sessions, s)
	d.closed = append(d.closed, false)
	return s, nil
}

func (d *dialer) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.sessions)
}

func (d *dialer) session(t *testing.T, n int) *session {
	t.Helper()
	waitFor(t, func() bool { return d.count() > n })
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sessions[n]
}

func (d *dialer) isClosed(n int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed[n]
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		runtime.Gosched()
	}
}

func expect(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case _, ok := <-ch:
		if !ok {
			t.Fatal("closed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no value")
	}
}

func none(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("a value")
	default:
	}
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

func TestChangesFiresOnConnectAndOnDeviceEvents(t *testing.T) {
	clk := clock.NewFake(t0)
	d := &dialer{}
	l := &logs{}
	ctx, cancel := context.WithCancel(context.Background())
	ch := Events{Log: l.log, Clock: clk, dial: d.dial}.Changes(ctx)
	s := d.session(t, 0)
	expect(t, ch) // the connect
	none(t, ch)

	s.event(proto.EventSinkSinkInput | proto.EventChange)
	s.event(proto.EventClient | proto.EventNew)
	// A sink event after the ignored ones shows that they did not count.
	s.event(proto.EventSink | proto.EventChange)
	expect(t, ch)
	s.event(proto.EventCard | proto.EventRemove)
	expect(t, ch)

	cancel()
	for range ch {
	}
	if !d.isClosed(0) {
		t.Error("the session is not closed")
	}
	if got := l.get(); len(got) != 0 {
		t.Errorf("logs %q", got)
	}
}

func TestChangesConnectsAgainWithBackoff(t *testing.T) {
	clk := clock.NewFake(t0)
	d := &dialer{errs: []error{nil, errors.New("connection refused"), nil}}
	l := &logs{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Events{Log: l.log, Clock: clk, dial: d.dial}.Changes(ctx)
	s := d.session(t, 0)
	expect(t, ch)

	// The server goes: a wait of 1 s, then a failed connect, a wait of 2 s.
	close(s.lost)
	waitFor(t, func() bool { return clk.Pending() == 1 })
	if !d.isClosed(0) {
		t.Error("the lost session is not closed")
	}
	clk.Advance(time.Second)
	waitFor(t, func() bool { return d.count() == 2 && clk.Pending() == 1 })
	none(t, ch)
	clk.Advance(1999 * time.Millisecond)
	if d.count() != 2 {
		t.Fatal("connected before 2 s")
	}
	clk.Advance(time.Millisecond)
	d.session(t, 2)
	expect(t, ch) // one value at each connect
	want := []string{"pulse: the sound server went; connecting again", "pulse: cannot connect: connection refused"}
	if got := l.get(); !slices.Equal(got, want) {
		t.Errorf("logs %q, want %q", got, want)
	}
}

func TestConnectWithNoServer(t *testing.T) {
	t.Setenv("PULSE_SERVER", "unix:"+t.TempDir()+"/none")
	if _, err := connect(context.Background()); err == nil {
		t.Fatal("no error")
	}
}

func TestCookiePaths(t *testing.T) {
	env := func(vars map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	}
	cases := []struct {
		name string
		vars map[string]string
		want []string
	}{
		{"PULSE_COOKIE only", map[string]string{"PULSE_COOKIE": "/c", "XDG_CONFIG_HOME": "/x", "HOME": "/h"}, []string{"/c"}},
		{"empty PULSE_COOKIE", map[string]string{"PULSE_COOKIE": "", "HOME": "/h"}, []string{""}},
		{"XDG_CONFIG_HOME first", map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"},
			[]string{"/x/pulse/cookie", "/h/.config/pulse/cookie", "/h/.pulse-cookie"}},
		{"empty XDG_CONFIG_HOME", map[string]string{"XDG_CONFIG_HOME": "", "HOME": "/h"},
			[]string{"/h/.config/pulse/cookie", "/h/.pulse-cookie"}},
		{"HOME only", map[string]string{"HOME": "/h"}, []string{"/h/.config/pulse/cookie", "/h/.pulse-cookie"}},
	}
	for _, c := range cases {
		if got := cookiePaths(env(c.vars)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestReadCookieFromTakesTheFirstFileThere(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	second := filepath.Join(dir, "second")
	third := filepath.Join(dir, "third")
	for path, data := range map[string]string{second: "two", third: "three"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := readCookieFrom([]string{missing, second, third})
	if err != nil || string(got) != "two" {
		t.Errorf("got %q, %v; want two", got, err)
	}
	got, err = readCookieFrom([]string{missing})
	if err != nil || !bytes.Equal(got, make([]byte, 256)) {
		t.Errorf("no file: got %d bytes, %v; want 256 zero bytes", len(got), err)
	}
	if _, err := readCookieFrom([]string{dir}); err == nil {
		t.Error("a directory: no error")
	}
}
