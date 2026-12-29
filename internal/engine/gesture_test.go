package engine

import (
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/modules/command"
)

// gestureConfig: key 0 has a long press, key 1 a double tap, key 2 both,
// key 3 neither. Dial 1 and dial 4 make the chord of the mode.
const gestureConfig = `{"keys": [
	{"label": "Long", "press": ["tap0"], "longPress": ["long0"]},
	{"label": "Double", "press": ["tap1"], "doubleTap": ["double1"]},
	{"label": "Both", "press": ["tap2"], "longPress": ["long2"], "doubleTap": ["double2"]},
	{"label": "Plain", "press": ["tap3"]}],
	"dials": [{"press": ["d0"]}, null, null, {"press": ["d3"]}],
	` + sleepOnDisplay + `}`

func newGestureRig(t *testing.T) *rig {
	t.Helper()
	g := newRig(t, gestureConfig, map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	return g
}

// ran gives the commands that ran, without the status runs.
func (g *rig) ran() []string { return g.r.took() }

// A key with no gesture acts on key down, as before.
func TestAKeyWithNoGestureActsOnKeyDown(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(3)
	if got := g.ran(); !slices.Equal(got, []string{"tap3"}) {
		t.Fatalf("ran %q", got)
	}
	g.advance(ms(600))
	g.keyUp(3)
	if got := g.ran(); !slices.Equal(got, []string{"tap3"}) || g.face(3).Hold != 0 {
		t.Errorf("ran %q, hold %v", got, g.face(3).Hold)
	}
}

// A key with a long press taps on the release before 500 ms. Nothing
// shows before 200 ms, so a tap does not flicker.
func TestALongPressKeyTapsOnRelease(t *testing.T) {
	g := newGestureRig(t)
	draws := g.s.keyDraws[0]
	g.keyDown(0)
	if len(g.ran()) != 0 {
		t.Fatalf("key down acted: %q", g.ran())
	}
	g.advance(ms(199))
	if g.face(0).Hold != 0 || g.s.keyDraws[0] != draws {
		t.Errorf("a ring before 200 ms: %+v", g.face(0))
	}
	g.advance(ms(100)) // 299 ms
	if h := g.face(0).Hold; h <= 0 || h >= 0.5 {
		t.Errorf("hold at 299 ms is %v", h)
	}
	g.keyUp(0)
	if got := g.ran(); !slices.Equal(got, []string{"tap0"}) {
		t.Errorf("ran %q", got)
	}
	if h := g.face(0).Hold; h != 0 {
		t.Errorf("the ring stayed: %v", h)
	}
	g.advance(ms(1000))
	if got := g.ran(); !slices.Equal(got, []string{"tap0"}) {
		t.Errorf("more ran later: %q", got)
	}
}

// At 500 ms the long press acts while the key is down; the release then
// does nothing.
func TestALongPressActsAt500msWhileHeld(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(0)
	g.advance(ms(499))
	if len(g.ran()) != 0 {
		t.Fatalf("acted early: %q", g.ran())
	}
	if h := g.face(0).Hold; h < 0.9 || h >= 1 {
		t.Errorf("hold at 499 ms is %v", h)
	}
	g.advance(ms(1))
	if got := g.ran(); !slices.Equal(got, []string{"long0"}) {
		t.Fatalf("ran %q", got)
	}
	if h := g.face(0).Hold; h != 1 {
		t.Errorf("the ring is not full: %v", h)
	}
	g.advance(ms(2000))
	g.keyUp(0)
	if got := g.ran(); !slices.Equal(got, []string{"long0"}) {
		t.Errorf("the release acted: %q", got)
	}
	if h := g.face(0).Hold; h != 0 {
		t.Errorf("the ring stayed after the release: %v", h)
	}
}

// The ring grows with the hold: 30 % at 290 ms, 70 % at 410 ms.
func TestTheRingGrowsFrom200To500ms(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(0)
	g.advance(ms(290))
	h30 := g.face(0).Hold
	g.advance(ms(120))
	h70 := g.face(0).Hold
	// The frames come every 40 ms, so the ring is up to one frame late.
	if h30 < 0.15 || h30 > 0.3 || h70 < 0.55 || h70 > 0.7 || h70 <= h30 {
		t.Errorf("holds %v, %v", h30, h70)
	}
}

// The times come from the theme.
func TestGestureTimesFromTheTheme(t *testing.T) {
	g := newRig(t, `{"theme": {"gestures": {"longPress": 800, "doubleTap": 400, "holdFrom": 300}},
		"keys": [{"press": ["tap"], "longPress": ["long"]}, {"press": ["t1"], "doubleTap": ["d1"]}]}`,
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	g.keyDown(0)
	g.advance(ms(299))
	if g.face(0).Hold != 0 {
		t.Error("ring before holdFrom")
	}
	g.advance(ms(400))
	if len(g.ran()) != 0 {
		t.Fatalf("acted at 699 ms: %q", g.ran())
	}
	g.advance(ms(101))
	if got := g.ran(); !slices.Equal(got, []string{"long"}) {
		t.Errorf("ran %q", got)
	}
	g.keyUp(0)
	g.keyDown(1)
	g.keyUp(1)
	g.advance(ms(399))
	if len(g.ran()) != 1 {
		t.Errorf("tap before the window ended: %q", g.ran())
	}
	g.advance(ms(1))
	if got := g.ran(); !slices.Equal(got, []string{"long", "t1"}) {
		t.Errorf("ran %q", got)
	}
}

// A key with a double tap: a single tap waits 250 ms after its release;
// a second push in that time is the double tap, on its key down.
func TestADoubleTap(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(1)
	g.advance(ms(90))
	g.keyUp(1)
	g.advance(ms(249))
	if len(g.ran()) != 0 {
		t.Fatalf("the tap did not wait: %q", g.ran())
	}
	g.advance(ms(1))
	if got := g.ran(); !slices.Equal(got, []string{"tap1"}) {
		t.Fatalf("single tap ran %q", got)
	}
	// Two taps, 120 ms apart.
	g.keyDown(1)
	g.advance(ms(80))
	g.keyUp(1)
	g.advance(ms(120))
	g.keyDown(1)
	if got := g.ran(); !slices.Equal(got, []string{"tap1", "double1"}) {
		t.Fatalf("double tap ran %q", got)
	}
	g.advance(ms(80))
	g.keyUp(1)
	g.advance(ms(1000))
	if got := g.ran(); !slices.Equal(got, []string{"tap1", "double1"}) {
		t.Errorf("more ran: %q", got)
	}
	// A key with a double tap and no long press shows no ring.
	g.keyDown(1)
	g.advance(ms(600))
	if g.face(1).Hold != 0 {
		t.Errorf("a ring on a key with no long press")
	}
	g.keyUp(1)
	g.advance(ms(250))
	if got := g.ran(); !slices.Equal(got, []string{"tap1", "double1", "tap1"}) {
		t.Errorf("ran %q", got)
	}
}

// A key with both: a hold is the long press; taps wait for the window.
func TestAKeyWithBothGestures(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(2)
	g.advance(ms(500))
	g.keyUp(2)
	g.advance(ms(300))
	if got := g.ran(); !slices.Equal(got, []string{"long2"}) {
		t.Fatalf("hold ran %q", got)
	}
	g.keyDown(2)
	g.advance(ms(100))
	g.keyUp(2)
	g.advance(ms(100))
	g.keyDown(2)
	g.advance(ms(600)) // the second push does not start a hold
	g.keyUp(2)
	g.advance(ms(300))
	if got := g.ran(); !slices.Equal(got, []string{"long2", "double2"}) {
		t.Errorf("ran %q", got)
	}
}

// A wake press does not start a hold, and its release does nothing.
func TestAWakePressStartsNoHold(t *testing.T) {
	g := newGestureRig(t)
	g.display(true)
	g.keyDown(0) // wakes the deck
	g.advance(ms(600))
	g.keyUp(0)
	g.advance(ms(600))
	if len(g.ran()) != 0 || g.face(0).Hold != 0 {
		t.Errorf("the wake press acted: %q, hold %v", g.ran(), g.face(0).Hold)
	}
	// The next push works.
	g.keyDown(0)
	g.keyUp(0)
	if got := g.ran(); !slices.Equal(got, []string{"tap0"}) {
		t.Errorf("ran %q", got)
	}
}

// When the deck sleeps during a hold, the hold ends without its action,
// and its release does nothing: it does not tap and does not wake the
// deck. A hold that fired before the sleep also swallows its release.
func TestSleepEndsAHold(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(0)
	g.advance(ms(300))
	g.display(true)
	g.advance(ms(600))
	if len(g.ran()) != 0 {
		t.Fatalf("the hold acted in the sleep: %q", g.ran())
	}
	g.keyUp(0)
	if !g.s.sleeping() || len(g.ran()) != 0 {
		t.Errorf("the release woke the deck (%v) or acted: %q", !g.s.sleeping(), g.ran())
	}
	g.display(false)
	// Fired, then the sleep, then the release.
	g.keyDown(0)
	g.advance(ms(500))
	g.display(true)
	g.keyUp(0)
	if !g.s.sleeping() || !slices.Equal(g.ran(), []string{"long0"}) {
		t.Errorf("after a fired hold: asleep %v, ran %q", g.s.sleeping(), g.ran())
	}
}

// A tap that waits for a second tap is dropped when the deck sleeps.
func TestSleepDropsAWaitingTap(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(1)
	g.keyUp(1)
	g.display(true)
	g.advance(ms(500))
	if len(g.ran()) != 0 {
		t.Errorf("ran %q", g.ran())
	}
}

// The configuration mode ends a hold; the release does nothing there.
func TestTheModeEndsAHold(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(0)
	g.advance(ms(300))
	g.chord()
	if !g.inMode() {
		t.Fatal("no mode")
	}
	g.advance(ms(600))
	g.keyUp(0)
	if len(g.ran()) != 0 {
		t.Errorf("ran %q", g.ran())
	}
	if g.face(0).Hold != 0 {
		t.Errorf("the ring stayed")
	}
	// A key down and up in the mode still compares as before.
	g.keyDown(0)
	if !g.s.panel(0).Wheel.Nix {
		t.Error("a held key does not compare")
	}
	g.keyUp(0)
	if g.s.panel(0).Wheel.Nix {
		t.Error("the compare stayed")
	}
}

// A lost deck ends a hold without its action.
func TestALostDeckEndsAHold(t *testing.T) {
	g := newGestureRig(t)
	g.keyDown(0)
	g.advance(ms(300))
	g.feed(input.Event{Kind: input.Lost})
	g.advance(ms(600))
	if len(g.ran()) != 0 || g.face(0).Hold != 0 {
		t.Errorf("ran %q, hold %v", g.ran(), g.face(0).Hold)
	}
	g.keyDown(0)
	g.keyUp(0)
	if got := g.ran(); !slices.Equal(got, []string{"tap0"}) {
		t.Errorf("ran %q", got)
	}
}
