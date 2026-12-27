// Package command runs the config's commands with os/exec: the Runner
// and the Follower of package provider. It works on any system. Port of
// src/exec.ts and the follower of src/triggers.ts.
package command

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/triggers"
)

// Runner runs commands with the daemon's environment.
type Runner struct{}

// Run runs argv and waits for it to end. It has no timeout. stdin is
// closed. It waits for all of stdout and stderr, as the TS did. A
// command that cannot start gives code 127 and the reason in Stderr. A
// command that a signal ends gives 128 + the signal, as Bun gave it.
func (Runner) Run(argv []string) provider.Result {
	if len(argv) == 0 {
		return provider.Result{Code: 127, Stderr: "no command"}
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = ChildEnv(os.Environ())
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return provider.Result{Code: 127, Stderr: startError(argv[0], err)}
	}
	_ = cmd.Wait()
	return provider.Result{Code: exitCode(cmd.ProcessState), Stdout: Text(stdout.Bytes()), Stderr: Text(stderr.Bytes())}
}

// startError gives the reason that a command did not start. A command
// that is not on the PATH has the text that Bun gave.
func startError(name string, err error) string {
	if errors.Is(err, exec.ErrNotFound) {
		return `Executable not found in $PATH: "` + name + `"`
	}
	return err.Error()
}

// exitCode gives the exit code, or 128 + the signal that ended it.
func exitCode(ps *os.ProcessState) int {
	if ps == nil {
		return 127
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}

// ChildEnv gives the environment of a command: env without the library
// path that the Nix wrapper of the TS build added. If TALLY_LIBRARY_PATH
// is set, each of its entries goes from LD_LIBRARY_PATH (and empty
// entries go too); LD_LIBRARY_PATH goes if nothing is left; and
// TALLY_LIBRARY_PATH goes. Port of childEnv in src/exec.ts.
func ChildEnv(env []string) []string {
	added, ok := lookup(env, "TALLY_LIBRARY_PATH")
	if !ok {
		return env
	}
	drop := map[string]bool{}
	for _, p := range strings.Split(added, ":") {
		drop[p] = true
	}
	lib, _ := lookup(env, "LD_LIBRARY_PATH")
	var kept []string
	for _, p := range strings.Split(lib, ":") {
		if p != "" && !drop[p] {
			kept = append(kept, p)
		}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if k == "TALLY_LIBRARY_PATH" || k == "LD_LIBRARY_PATH" {
			continue
		}
		out = append(out, kv)
	}
	if len(kept) > 0 {
		out = append(out, "LD_LIBRARY_PATH="+strings.Join(kept, ":"))
	}
	return out
}

// lookup gives the last value of a name in env, as os.Getenv does.
func lookup(env []string, name string) (string, bool) {
	v, ok := "", false
	for _, kv := range env {
		if k, val, _ := strings.Cut(kv, "="); k == name {
			v, ok = val, true
		}
	}
	return v, ok
}

// Text turns output bytes into text as the TS did (Response.text()): a
// UTF-8 byte order mark at the start goes, and each bad UTF-8 sequence
// becomes U+FFFD, as the WHATWG decoder does.
func Text(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size <= 1 {
			b.WriteRune(utf8.RuneError)
			data = data[badPrefix(data):]
			continue
		}
		b.WriteRune(r)
		data = data[size:]
	}
	return b.String()
}

// badPrefix gives the length of the maximal bad part at the start of
// data, as the WHATWG UTF-8 decoder takes it: a lead byte with the
// continuation bytes that may follow it, up to the first that may not.
func badPrefix(data []byte) int {
	c := data[0]
	var need int
	lo, hi := byte(0x80), byte(0xBF)
	switch {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c >= 0xE0 && c <= 0xEF:
		need = 2
		if c == 0xE0 {
			lo = 0xA0
		} else if c == 0xED {
			hi = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		need = 3
		if c == 0xF0 {
			lo = 0x90
		} else if c == 0xF4 {
			hi = 0x8F
		}
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(data) {
		b := data[n]
		if b < lo || b > hi {
			break
		}
		lo, hi = 0x80, 0xBF
		n++
	}
	return n
}

// Follower runs long-lived commands, and starts them again when they end.
// Its stdout tells of changes; its stderr goes to the daemon's stderr
// (the journal).
type Follower struct {
	// Log writes one line to the log, as "<command> ended (exit 1); starting it again".
	Log func(string)
	// Clock times the waits between runs. Nil is the system clock.
	Clock clock.Clock

	// start starts a process; nil is os/exec. Tests change it.
	start func(ctx context.Context, argv []string, stdout *lineWriter) (wait func() int, err error)
}

// Lines runs argv until ctx ends. The channel gets one value at each
// start and one for each chunk of output that has a complete line.
// Values that the reader did not take yet merge into one. When ctx ends,
// the command gets SIGTERM and the channel closes.
func (f Follower) Lines(ctx context.Context, argv []string) <-chan struct{} {
	out := make(chan struct{}, 1)
	log := f.Log
	if log == nil {
		log = func(string) {}
	}
	clk := f.Clock
	if clk == nil {
		clk = clock.Real()
	}
	start := f.start
	if start == nil {
		start = startProcess
	}
	signal := func() {
		select {
		case out <- struct{}{}:
		default:
		}
	}
	go func() {
		defer close(out)
		var backoff triggers.Backoff
		show := provider.Show(argv)
		for ctx.Err() == nil {
			began := clk.Now()
			wait, err := start(ctx, argv, &lineWriter{line: signal})
			if err != nil {
				log(show + ": " + err.Error())
			} else {
				// Whatever changed while it was not running.
				signal()
				code := wait()
				if ctx.Err() == nil {
					log(show + " ended (exit " + strconv.Itoa(code) + "); starting it again")
				}
			}
			if ctx.Err() != nil {
				return
			}
			if !sleep(ctx, clk, backoff.Next(clk.Now().Sub(began))) {
				return
			}
		}
	}()
	return out
}

// sleep waits for d or the end of ctx. It is false when ctx ended.
func sleep(ctx context.Context, clk clock.Clock, d time.Duration) bool {
	done := make(chan struct{})
	t := clk.AfterFunc(d, func() { close(done) })
	select {
	case <-done:
		return true
	case <-ctx.Done():
		t.Stop()
		return false
	}
}

// startProcess starts argv with stdout to w and stderr to the daemon's.
// The end of ctx sends SIGTERM, as the TS kill() did.
func startProcess(ctx context.Context, argv []string, w *lineWriter) (func() int, error) {
	if len(argv) == 0 {
		return nil, errors.New("no command")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.Env = ChildEnv(os.Environ())
	cmd.Stdout = w
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, errors.New(startError(argv[0], err))
	}
	return func() int {
		_ = cmd.Wait()
		return exitCode(cmd.ProcessState)
	}, nil
}

// lineWriter calls line once for each chunk of output that ends at least
// one line. The TS kept the part of a line with no end for the next
// chunk; only the line ends count, so it needs no buffer here.
type lineWriter struct {
	line func()
}

func (w *lineWriter) Write(p []byte) (int, error) {
	if bytes.IndexByte(p, '\n') >= 0 {
		w.line()
	}
	return len(p), nil
}

var (
	_ provider.Runner   = Runner{}
	_ provider.Follower = Follower{}
)
