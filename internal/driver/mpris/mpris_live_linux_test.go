//go:build live

package mpris

import (
	"context"
	"testing"
	"time"
)

// TestLive reads the user's session bus: playerctld's players and the
// track. It changes nothing.
// Run it with -tags live.
func TestLive(t *testing.T) {
	m := &Media{}
	defer m.Close()
	track, ok, err := m.Now(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("go: ok %v, line %q", ok, line(track))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	select {
	case <-m.Changes(ctx):
	case <-time.After(5 * time.Second):
		t.Fatal("no value at connect")
	}
}
