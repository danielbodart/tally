package sim

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module/modtest"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/testkit"
)

// The real cec module on the room's bus: "cec.on projector" sees the
// warm-up as "warming", and ends when the projector reports "on".
func TestTheCECModuleOnTheRoom(t *testing.T) {
	h := modtest.New(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	t.Cleanup(h.Close)
	room := New(Options{Clock: testkit.SettledClock{Fake: h.FakeClock(), Settle: h.Settle}, Timings: DefaultTimings()})
	t.Cleanup(func() { _ = room.Close() })
	h.Mount(cec.New(room.Drivers().CEC), cec.Config{Setup: cec.Setup{Adapter: "auto", OSDName: "tally"},
		Every: 2 * time.Second, Devices: []cec.Device{
			{ID: "projector", Path: "0.0.0.0", Absent: "warming"},
			{ID: "bluray", Path: "1.3.0.0", Absent: "absent"},
		}})
	var mu sync.Mutex
	var seen []string
	h.OnLoop(func() {
		h.Watch(core.SourceRef{Name: cec.PowerSource, Args: []string{"projector"}}, func(s state.State) {
			mu.Lock()
			defer mu.Unlock()
			if len(seen) == 0 || seen[len(seen)-1] != s.Name {
				seen = append(seen, s.Name)
			}
		})
	})
	h.Advance(0)
	res := make(chan core.Result, 1)
	h.Do(core.ActionRef{Name: cec.On, Args: []string{"projector"}}, func(r core.Result) { res <- r })
	var r core.Result
	for i := 0; ; i++ {
		if i > 60 {
			t.Fatal("cec.on projector did not end in 60 s")
		}
		h.Advance(time.Second)
		select {
		case r = <-res:
		default:
			continue
		}
		break
	}
	if r.Failed() {
		t.Errorf("cec.on projector: %+v", r)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"offline", "standby", "warming", "on"}; !slices.Equal(seen, want) {
		t.Errorf("states %q, want %q", seen, want)
	}
}
