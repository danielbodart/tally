package engine

import (
	"testing"

	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// slowRig is a command key whose press waits for the test.
func slowRig(t *testing.T, code int) (*rig, chan struct{}) {
	t.Helper()
	hold := make(chan struct{})
	var g *rig
	g = newRig(t, `{"keys": [{"label": "Lights", "press": ["lights"], "status": ["lights-status"]}]}`,
		map[string]func([]string) command.Output{
			"lights":        func([]string) command.Output { g.r.hold(hold); return command.Output{Code: code} },
			"lights-status": out("on"),
		})
	g.e.Start()
	g.settle()
	return g, hold
}

// A press that still runs after 200 ms shows the word RUNNING and the
// lapping ring until it ends. Before 200 ms, nothing shows.
func TestSlowCommandRing(t *testing.T) {
	g, hold := slowRig(t, 0)
	g.keyDown(0)
	g.keyUp(0)
	g.waitFor(t, "the command runs", func() bool { return len(g.r.took()) == 2 })
	g.advance(ms(160))
	if f := g.face(0); f.Hold != 0 {
		t.Fatalf("ring before 200 ms: %+v", f)
	}
	g.advance(ms(40))
	if f := g.face(0); !near(f.Hold, minRing) || f.Badge != view.BadgeNone || f.Sub != view.RunningWord || f.Tone != theme.RunningTone || f.RingTone != theme.RunningTone {
		t.Errorf("at 200 ms %+v", f)
	}
	g.advance(ms(400))
	if f := g.face(0); !near(f.Hold, 0.4) {
		t.Errorf("at 600 ms %+v", f)
	}
	// It laps: at 1.2 s, the ring starts again at the top.
	g.advance(ms(1000))
	if f := g.face(0); !near(f.Hold, 0.4) {
		t.Errorf("at 1.6 s %+v", f)
	}
	release(g.e, hold)
	g.settle()
	if f := g.face(0); f.Hold != 0 || f.Warn {
		t.Errorf("after the end %+v", f)
	}
	draws := g.s.keyDraws[0]
	g.advance(ms(400))
	if g.s.keyDraws[0] != draws {
		t.Error("the ring ticks after the end")
	}
}

// A fast command shows no ring.
func TestFastCommandNoRing(t *testing.T) {
	g, hold := slowRig(t, 0)
	g.keyDown(0)
	g.keyUp(0)
	g.waitFor(t, "the command runs", func() bool { return len(g.r.took()) == 2 })
	g.advance(ms(120))
	release(g.e, hold)
	g.settle()
	draws := g.s.keyDraws[0]
	g.advance(ms(400))
	if f := g.face(0); f.Hold != 0 || g.s.keyDraws[0] != draws {
		t.Errorf("ring after a fast command: %+v, %d draws", f, g.s.keyDraws[0]-draws)
	}
}

// A slow command that fails shows the failure face, with no ring.
func TestSlowCommandFails(t *testing.T) {
	g, hold := slowRig(t, 1)
	g.keyDown(0)
	g.keyUp(0)
	g.waitFor(t, "the command runs", func() bool { return len(g.r.took()) == 2 })
	g.advance(ms(400))
	if g.face(0).Hold == 0 {
		t.Fatal("no ring")
	}
	release(g.e, hold)
	g.settle()
	if f := g.face(0); !f.Warn || f.Hold != 0 {
		t.Errorf("failure %+v", f)
	}
}

// A camera that starts laps the ring, in the colour of all that runs, until
// the ATEM connects.
func TestStartingRing(t *testing.T) {
	g, _ := newCameraRig(t, true)
	if f := g.face(0); f.Sub != view.RunningWord || !near(f.Hold, minRing) || f.RingTone != theme.RunningTone || f.Badge != view.BadgeNone {
		t.Errorf("starting %+v", f)
	}
	g.advance(ms(1320))
	if f := g.face(0); !near(f.Hold, 0.32) {
		t.Errorf("at 1.32 s %+v", f)
	}
	g.fadeTo(t, atem.Live, "Ready")
	if f := g.face(0); f.Hold != 0 {
		t.Errorf("ready %+v", f)
	}
	draws := g.s.keyDraws[0]
	g.advance(ms(400))
	if g.s.keyDraws[0] != draws {
		t.Error("the ring ticks after the ATEM connected")
	}
	// Offline again with the power on: the ring laps again.
	g.fade.set(atem.Offline)
	g.waitFor(t, "starting", func() bool { return g.face(0).Sub == view.RunningWord })
	g.advance(ms(200))
	if f := g.face(0); !near(f.Hold, 0.2) {
		t.Errorf("starting again %+v", f)
	}
}
