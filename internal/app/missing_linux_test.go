package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/cli"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/surface"
)

// lines keeps the log of a daemon.
type lines struct {
	mu  sync.Mutex
	all strings.Builder
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.all.Write(b)
}

func (l *lines) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.all.String()
}

// No device is necessary for a start: with no deck, remote, receiver,
// CEC adapter and IR emitter, the daemon writes a line for each one and
// runs until its signal.
func TestStartsWithEveryDeviceMissing(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	layout, err := os.ReadFile(filepath.Join("..", "..", "examples", "avdeck", "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	// 192.0.2.0/24 is for documentation: no computer has an address in it.
	text := strings.NewReplacer("playroom-avr.lan", "127.0.0.1", `"kind": "harmony"`, `"kind": "harmony", "listen": "192.0.2.2:5578", "remote": "192.0.2.1:5578"`).Replace(string(layout))
	path := filepath.Join(t.TempDir(), "layout.json")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := func(string) (ir.Device, error) { return nil, errors.New("no such device") }
	system := func(log func(string)) cli.System {
		sys := With(log, Drivers{Denon: denon.Options{Dial: denon.Net}, IR: ir.Options{Open: missing}})
		sys.Decks, sys.Surfaces = surface.None{}, true
		return sys
	}
	var out, log lines
	code := make(chan int, 1)
	go func() { code <- cli.Main("test", system, []string{"--config", path}, &out, &log) }()
	want := []string{"no Stream Deck + yet; waiting", "sofa: cannot listen on 192.0.2.2:5578 yet", "no such device", "denon 127.0.0.1: "}
	deadline := time.After(20 * time.Second)
	for _, w := range want {
		for !strings.Contains(log.text(), w) {
			select {
			case c := <-code:
				t.Fatalf("ended with code %d:\n%s", c, log.text())
			case <-deadline:
				t.Fatalf("no %q in the log:\n%s", w, log.text())
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if c := <-code; c != 0 {
		t.Errorf("code %d:\n%s", c, log.text())
	}
}
