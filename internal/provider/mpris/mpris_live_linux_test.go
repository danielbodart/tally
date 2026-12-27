//go:build live

package mpris

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/provider/command"
	"github.com/danielbodart/tally/internal/status"
)

// TestLive reads the user's session bus: playerctld's players and the
// track, next to what playerctl and busctl give. It changes nothing.
// Run it with -tags live.
func TestLive(t *testing.T) {
	m := &Media{}
	defer m.Close()
	track, ok, err := m.Now(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("go: ok %v, line %q", ok, status.MediaLine(track))
	if out, err := exec.Command("busctl", status.PlayerNamesArgv()[1:]...).Output(); err == nil {
		t.Logf("busctl: %s", out)
	}
	ts := status.MediaStatus(command.Runner{})
	t.Logf("playerctl: code %d, stdout %q, stderr %q", ts.Code, ts.Stdout, ts.Stderr)
	if (ts.Code == 0) != ok {
		t.Errorf("playerctl and Now differ on the player")
	}
	if ok && !sameLine(status.MediaLine(track), ts.Stdout) {
		t.Errorf("the tracks differ")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	select {
	case <-m.Changes(ctx):
	case <-time.After(5 * time.Second):
		t.Fatal("no value at connect")
	}
}
