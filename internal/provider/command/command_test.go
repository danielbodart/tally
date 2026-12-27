package command

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
)

func sh(script string) []string { return []string{"/bin/sh", "-c", script} }

func TestRun(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want provider.Result
	}{
		{"output", sh("printf 'a\\nb'; printf err >&2"), provider.Result{Code: 0, Stdout: "a\nb", Stderr: "err"}},
		{"exit code", sh("echo no; exit 3"), provider.Result{Code: 3, Stdout: "no\n"}},
		{"stdin is closed", sh("cat; echo done"), provider.Result{Stdout: "done\n"}},
		{"signal", sh("kill -TERM $$"), provider.Result{Code: 143}},
		{"not found", []string{"tally-no-such-command"},
			provider.Result{Code: 127, Stderr: `Executable not found in $PATH: "tally-no-such-command"`}},
		{"bom and bad utf-8", sh(`printf '\357\273\277a\377b\342\202'`), provider.Result{Stdout: "a\uFFFDb\uFFFD"}},
		{"no shell", []string{"echo", "$HOME", "a b"}, provider.Result{Stdout: "$HOME a b\n"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := (Runner{}).Run(c.argv); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRunCannotStart(t *testing.T) {
	r := (Runner{}).Run([]string{t.TempDir()})
	if r.Code != 127 || r.Stderr == "" {
		t.Errorf("got %+v", r)
	}
}

func TestRunGetsTheEnvironment(t *testing.T) {
	t.Setenv("TALLY_TEST_VALUE", "x y")
	t.Setenv("TALLY_LIBRARY_PATH", "/nix/hid")
	t.Setenv("LD_LIBRARY_PATH", "/nix/hid:/mine")
	r := (Runner{}).Run(sh(`printf '%s|%s|%s' "$TALLY_TEST_VALUE" "$LD_LIBRARY_PATH" "${TALLY_LIBRARY_PATH-unset}"`))
	if r.Stdout != "x y|/mine|unset" {
		t.Errorf("got %q", r.Stdout)
	}
}

func TestChildEnv(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"A=1"}, []string{"A=1"}},
		{[]string{"A=1", "LD_LIBRARY_PATH=/x"}, []string{"A=1", "LD_LIBRARY_PATH=/x"}},
		{[]string{"TALLY_LIBRARY_PATH=/n", "LD_LIBRARY_PATH=/n:/m::/k", "A=1"}, []string{"A=1", "LD_LIBRARY_PATH=/m:/k"}},
		{[]string{"TALLY_LIBRARY_PATH=/n:/m", "LD_LIBRARY_PATH=/n:/m"}, []string{}},
		{[]string{"TALLY_LIBRARY_PATH=/n"}, []string{}},
		{[]string{"TALLY_LIBRARY_PATH=", "LD_LIBRARY_PATH=:/a:"}, []string{"LD_LIBRARY_PATH=/a"}},
	}
	for _, c := range cases {
		if got := ChildEnv(c.in); !slices.Equal(got, c.want) {
			t.Errorf("ChildEnv(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestText(t *testing.T) {
	cases := map[string]string{
		"plain":                 "plain",
		"\uFEFFbom":             "bom",
		"a\uFEFF":               "a\uFEFF",
		"\xe2\x82":              "\uFFFD",
		"\xe2\x82x":             "\uFFFDx",
		"\xff\xfe":              "\uFFFD\uFFFD",
		"\xed\xa0\x80":          "\uFFFD\uFFFD\uFFFD",
		"\xf0\x9f\x98":          "\uFFFD",
		"\xf0\x9f\x98\x80 ok":   "\U0001F600 ok",
		"\xc0\xaf":              "\uFFFD\uFFFD",
		"\xf4\x90\x80\x80":      "\uFFFD\uFFFD\uFFFD\uFFFD",
		"\xe0\x80\x80":          "\uFFFD\uFFFD\uFFFD",
		"x\xf0\x9f\x98\xf0\x9f": "x\uFFFD\uFFFD",
	}
	for in, want := range cases {
		if got := Text([]byte(in)); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

// fakeProcs is a fake start: each start is a process that the test ends.
type fakeProcs struct {
	mu     sync.Mutex
	starts []*fakeProc
	fail   []error // the error of each start, in order; nil starts
}

type fakeProc struct {
	w    *lineWriter
	exit chan int
	ctx  context.Context
}

func (f *fakeProcs) start(ctx context.Context, argv []string, w *lineWriter) (func() int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := len(f.starts)
	f.starts = append(f.starts, nil)
	if n < len(f.fail) && f.fail[n] != nil {
		return nil, f.fail[n]
	}
	p := &fakeProc{w: w, exit: make(chan int, 1), ctx: ctx}
	f.starts[n] = p
	return func() int {
		select {
		case c := <-p.exit:
			return c
		case <-ctx.Done():
			return 143
		}
	}, nil
}

func (f *fakeProcs) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts)
}

// proc waits for the nth start.
func (f *fakeProcs) proc(t *testing.T, n int) *fakeProc {
	t.Helper()
	waitFor(t, func() bool { return f.count() > n })
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts[n]
}

// waitFor yields until cond holds. It does not sleep.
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

func TestFollowerLinesAndRestarts(t *testing.T) {
	clk := clock.NewFake(t0)
	procs := &fakeProcs{}
	l := &logs{}
	f := Follower{Log: l.log, Clock: clk, start: procs.start}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := f.Lines(ctx, []string{"watch", "a b"})

	p := procs.proc(t, 0)
	expect(t, ch) // the start
	p.w.Write([]byte("no end yet"))
	none(t, ch)
	p.w.Write([]byte(" now\nand more"))
	expect(t, ch)
	p.w.Write([]byte("\n\n"))
	expect(t, ch)

	// It ends: a log line, a wait of 1 s, then a new start.
	p.exit <- 2
	waitFor(t, func() bool { return clk.Pending() == 1 })
	if got := l.get(); !slices.Equal(got, []string{"watch 'a b' ended (exit 2); starting it again"}) {
		t.Fatalf("logs %q", got)
	}
	clk.Advance(999 * time.Millisecond)
	if procs.count() != 1 {
		t.Fatal("started before 1 s")
	}
	clk.Advance(time.Millisecond)
	p = procs.proc(t, 1)
	expect(t, ch)

	// The second wait is 2 s.
	p.exit <- 0
	waitFor(t, func() bool { return clk.Pending() == 1 })
	clk.Advance(1999 * time.Millisecond)
	if procs.count() != 2 {
		t.Fatal("started before 2 s")
	}
	clk.Advance(time.Millisecond)
	p = procs.proc(t, 2)
	expect(t, ch)

	// A run of more than 30 s takes the wait back to 1 s.
	clk.Advance(31 * time.Second)
	p.exit <- 1
	waitFor(t, func() bool { return clk.Pending() == 1 })
	clk.Advance(time.Second)
	procs.proc(t, 3)

	cancel()
	for range ch {
	}
	if got := l.get(); len(got) != 3 {
		t.Errorf("a stop logged: %q", got)
	}
}

func TestFollowerStartErrorWaitsAndTriesAgain(t *testing.T) {
	clk := clock.NewFake(t0)
	procs := &fakeProcs{fail: []error{errString("no such file"), errString("no such file")}}
	l := &logs{}
	f := Follower{Log: l.log, Clock: clk, start: procs.start}
	ctx, cancel := context.WithCancel(context.Background())
	ch := f.Lines(ctx, []string{"gone"})
	waitFor(t, func() bool { return clk.Pending() == 1 })
	none(t, ch)
	clk.Advance(time.Second)
	waitFor(t, func() bool { return procs.count() == 2 && clk.Pending() == 1 })
	clk.Advance(2 * time.Second)
	procs.proc(t, 2)
	expect(t, ch)
	if got := l.get(); !slices.Equal(got, []string{"gone: no such file", "gone: no such file"}) {
		t.Errorf("logs %q", got)
	}
	cancel()
	for range ch {
	}
}

func TestFollowerStopDuringTheWait(t *testing.T) {
	clk := clock.NewFake(t0)
	procs := &fakeProcs{}
	f := Follower{Clock: clk, start: procs.start}
	ctx, cancel := context.WithCancel(context.Background())
	ch := f.Lines(ctx, []string{"x"})
	procs.proc(t, 0).exit <- 0
	waitFor(t, func() bool { return clk.Pending() == 1 })
	cancel()
	for range ch {
	}
	if clk.Pending() != 0 {
		t.Error("the wait timer still runs")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// TestFollowerRealProcess runs a real command: its lines come, and the
// end of ctx stops it with SIGTERM.
func TestFollowerRealProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	l := &logs{}
	ch := Follower{Log: l.log}.Lines(ctx, sh("echo one; read x < /dev/null; while :; do sleep 1; done"))
	expect(t, ch)
	cancel()
	for range ch {
	}
	for _, line := range l.get() {
		if strings.Contains(line, "ended") {
			t.Errorf("a stop logged: %q", line)
		}
	}
}
