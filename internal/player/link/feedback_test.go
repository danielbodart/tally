package link_test

import (
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
)

// Each Buzz comes once, also over a bad net and for a player or a tally
// that starts again. One before the player is there never comes.
func TestBuzzComesOnce(t *testing.T) {
	for seed := range uint64(20) {
		r := newRig(t, seed, faults(0.05))
		id, blocks := testBook(1, 1)
		r.tally.Show(id, blocks)
		r.tally.Buzz(wire.BuzzFind)
		connected := func(n int) func() bool {
			return func() bool { return len(outputs[link.Connected](r)) == n }
		}
		r.until("the player is there", connected(1))
		wait := func() {
			for range 5000 {
				r.clk.Advance(time.Millisecond)
			}
		}
		wait()
		var want []wire.Buzz
		check := func(what string) {
			t.Helper()
			wait()
			if got := r.player.Buzzes(); !slices.Equal(got, want) {
				t.Fatalf("seed %d, %s: buzzes %v, want %v", seed, what, got, want)
			}
		}
		check("before")
		for _, b := range []wire.Buzz{wire.BuzzFail, wire.BuzzFail, wire.BuzzTick} {
			r.tally.Buzz(b)
			want = append(want, b)
			check("a buzz")
		}
		r.startPlayer(2)
		r.until("the new player is there", connected(2))
		want = nil
		check("a new player")
		r.tally.Buzz(wire.BuzzFail)
		want = append(want, wire.BuzzFail)
		check("a buzz of the new player")
		r.startTally(2)
		r.tally.Show(id, blocks)
		r.until("the new tally is there", connected(3))
		check("a new tally")
	}
}

func TestBatteryOfALaterHello(t *testing.T) {
	r := newRig(t, 1, faults(0))
	r.until("the player is there", func() bool { return len(outputs[link.Connected](r)) == 1 })
	r.player.SetBattery(80)
	r.until("the battery comes", func() bool { return len(outputs[link.Battery](r)) == 1 })
	for range 5000 {
		r.clk.Advance(time.Millisecond)
	}
	if got := outputs[link.Battery](r); len(got) != 1 || got[0] != (link.Battery{Percent: 80, OnPower: true}) {
		t.Errorf("battery %+v", got)
	}
}
