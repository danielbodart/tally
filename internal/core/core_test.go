package core

import (
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/golden"
)

// The vectors of scripts/golden.ts.

type behaviour struct {
	TickCoalescer []struct {
		Script []string
		Sends  [][]int
	}
	Serial []struct {
		Script []string
		Steps  []struct {
			Started  int
			Resolved []int
		}
	}
	Debounce []struct {
		Window int
		Calls  []int
		Fires  []int
	}
}

func load(t *testing.T) behaviour {
	var b behaviour
	golden.JSON(t, "vectors/behaviour.json", &b)
	if len(b.TickCoalescer) == 0 || len(b.Serial) == 0 || len(b.Debounce) == 0 {
		t.Fatal("no vectors")
	}
	return b
}

func TestCoalescerVectors(t *testing.T) {
	for _, c := range load(t).TickCoalescer {
		var sent []int
		var waiting []func()
		co := NewCoalescer(func(ticks int, done func()) {
			sent = append(sent, ticks)
			waiting = append(waiting, done)
		}, nil)
		for i, step := range c.Script {
			switch step {
			case "ok", "fail":
				if len(waiting) > 0 {
					w := waiting[0]
					waiting = waiting[1:]
					w()
				}
			default:
				n := 0
				for _, ch := range step[1:] {
					n = n*10 + int(ch-'0')
				}
				if step[0] == '-' {
					n = -n
				}
				co.Add(n)
			}
			if !slices.Equal(sent, c.Sends[i]) && !(len(sent) == 0 && len(c.Sends[i]) == 0) {
				t.Errorf("%v step %d: sent %v, want %v", c.Script, i, sent, c.Sends[i])
			}
		}
	}
}

func TestSerialVectors(t *testing.T) {
	for _, c := range load(t).Serial {
		started := 0
		var waiting []func()
		s := NewSerial(func(done func()) {
			started++
			waiting = append(waiting, done)
		})
		var resolved []int
		calls := 0
		for i, step := range c.Script {
			if step == "run" {
				id := calls
				calls++
				s.Run(func() { resolved = append(resolved, id) })
			} else if len(waiting) > 0 {
				w := waiting[0]
				waiting = waiting[1:]
				w()
			}
			slices.Sort(resolved)
			want := c.Steps[i]
			if started != want.Started || !(slices.Equal(resolved, want.Resolved) || len(resolved)+len(want.Resolved) == 0) {
				t.Errorf("%v step %d: started %d resolved %v, want %+v", c.Script, i, started, resolved, want)
			}
		}
	}
}

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func TestDebounceVectors(t *testing.T) {
	for _, c := range load(t).Debounce {
		clk := clock.NewFake(t0)
		var fires []int
		d := NewDebounce(clk, time.Duration(c.Window)*time.Millisecond, func() {
			fires = append(fires, int(clk.Now().Sub(t0)/time.Millisecond))
		})
		at := 0
		for _, call := range c.Calls {
			clk.Advance(time.Duration(call-at) * time.Millisecond)
			at = call
			d.Call()
		}
		clk.Advance(10 * time.Second)
		if !slices.Equal(fires, c.Fires) {
			t.Errorf("calls %v: fires %v, want %v", c.Calls, fires, c.Fires)
		}
		if d.Calls() != len(c.Calls) {
			t.Errorf("calls %v: Calls() = %d", c.Calls, d.Calls())
		}
	}
}

func TestCoalescerAim(t *testing.T) {
	var log []string
	var waiting []func()
	co := NewCoalescer(func(ticks int, done func()) {
		log = append(log, "send")
		waiting = append(waiting, done)
	}, func(target float64, done func()) {
		log = append(log, "aim")
		waiting = append(waiting, done)
	})
	co.Add(1)  // sends at once
	co.Add(2)  // waits
	co.To(10)  // drops the 2
	co.To(20)  // only the newest target
	co.Add(-1) // after the target
	next := func() { w := waiting[0]; waiting = waiting[1:]; w() }
	next()
	next()
	next()
	if want := []string{"send", "aim", "send"}; !slices.Equal(log, want) {
		t.Errorf("got %v, want %v", log, want)
	}
	if len(waiting) != 0 {
		t.Errorf("%d waiting", len(waiting))
	}
	NewCoalescer(func(int, func()) { t.Error("sent") }, nil).To(5)
}

func TestDebounceStop(t *testing.T) {
	clk := clock.NewFake(t0)
	fired := false
	d := NewDebounce(clk, 50*time.Millisecond, func() { fired = true })
	d.Call()
	d.Stop()
	d.Call()
	clk.Advance(time.Second)
	if fired || clk.Pending() != 0 {
		t.Errorf("fired %v, pending %d", fired, clk.Pending())
	}
	if d.Calls() != 2 {
		t.Errorf("calls %d", d.Calls())
	}
}
