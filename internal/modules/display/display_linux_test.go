package display

import (
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/state"
)

// On a system with no session bus (the AV deck's Raspberry Pi), the
// real driver gives the state "none" and one log line, not a failure.
func TestLinuxWithNoSessionBusIsNone(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+t.TempDir()+"/no-bus")
	h := modtest.New(t0)
	defer h.Close()
	var logs []string
	o := Linux(func(s string) { h.Log(s) })
	h.Mount(New(o), nil)
	got := make(chan string, 4)
	h.OnLoop(func() {
		h.Watch(ref, func(s state.State) { got <- s.Name })
	})
	if name := <-got; name != "none" {
		t.Fatalf("state %q", name)
	}
	h.Settle()
	logs = h.Logs()
	if len(logs) != 1 || !strings.HasPrefix(logs[0], "display: cannot connect to the session bus: ") {
		t.Errorf("logs %q", logs)
	}
	if slices.ContainsFunc(logs, func(l string) bool { return strings.Contains(l, "screen") }) {
		t.Errorf("an old prefix: %q", logs)
	}
}
