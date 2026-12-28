package engine

import (
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
)

// blinkConfig has two keys whose state "alert" blinks, and a key that
// does not blink.
const blinkConfig = `{"keys": [
	{"label": "A", "status": ["s0"], "refresh": ["audio"], "states": {"alert": {"tone": "alert", "blink": true}, "on": {"tone": "active"}}},
	{"label": "B", "status": ["s1"], "refresh": ["audio"], "states": {"alert": {"tone": "alert", "blink": true}}},
	{"label": "C", "status": ["s2"], "refresh": ["audio"], "states": {"alert": {"tone": "alert"}}}
	],
	"dials": [{"press": ["mic"]}, null, null, {"press": ["pause"]}]}`

// outputs are status outputs that a test changes.
type outputs struct {
	mu sync.Mutex
	m  map[string]string
}

func (o *outputs) set(cmd, stdout string) {
	o.mu.Lock()
	o.m[cmd] = stdout
	o.mu.Unlock()
}

func (o *outputs) answer(argv []string) provider.Result {
	o.mu.Lock()
	defer o.mu.Unlock()
	return provider.Result{Stdout: o.m[argv[0]]}
}

func newBlinkRig(t *testing.T, cfg string, out map[string]string) (*rig, *outputs) {
	t.Helper()
	o := &outputs{m: out}
	g := newRig(t, cfg, map[string]func([]string) provider.Result{"*": o.answer})
	g.e.Start()
	g.settle()
	return g, o
}

func (g *rig) refresh() {
	g.t.fire(config.TriggerAudio)
	g.settle()
}

func (g *rig) tone(i int) string { return g.face(i).Tone }

func TestBlinkSwapsWithIdle(t *testing.T) {
	g, _ := newBlinkRig(t, blinkConfig, map[string]string{"s0": "alert"})
	f := g.face(0)
	if f.Tone != "alert" || !f.Blink || f.Label != "A" {
		t.Fatalf("start %+v", f)
	}
	if g.clk.Pending() != 1 {
		t.Fatalf("pending %d", g.clk.Pending())
	}
	g.advance(499 * time.Millisecond)
	if g.tone(0) != "alert" {
		t.Errorf("off too soon")
	}
	g.advance(time.Millisecond)
	if f := g.face(0); f.Tone != "idle" || f.Label != "A" {
		t.Errorf("off phase %+v", f)
	}
	g.advance(500 * time.Millisecond)
	if g.tone(0) != "alert" {
		t.Errorf("on phase %q", g.tone(0))
	}
}

func TestNoTimerWithoutBlink(t *testing.T) {
	g, o := newBlinkRig(t, blinkConfig, map[string]string{"s0": "on", "s2": "alert"})
	if g.clk.Pending() != 0 {
		t.Fatalf("a timer runs: %d", g.clk.Pending())
	}
	o.set("s0", "alert")
	g.refresh()
	if g.clk.Pending() != 1 {
		t.Fatalf("no blink: %d", g.clk.Pending())
	}
	g.advance(500 * time.Millisecond)
	if g.tone(0) != "idle" {
		t.Fatalf("no off phase")
	}
	// The state ends in the off phase: the key shows its new state, and
	// the timer stops.
	o.set("s0", "on")
	g.refresh()
	if g.tone(0) != "active" || g.clk.Pending() != 0 {
		t.Errorf("tone %q, pending %d", g.tone(0), g.clk.Pending())
	}
	// A new blink starts in the on phase.
	o.set("s0", "alert")
	g.refresh()
	if g.tone(0) != "alert" {
		t.Errorf("restart %q", g.tone(0))
	}
}

func TestBlinkingKeysShareOnePhase(t *testing.T) {
	g, o := newBlinkRig(t, blinkConfig, map[string]string{"s0": "alert", "s2": "alert"})
	g.advance(250 * time.Millisecond)
	// Key 1 starts to blink in the middle of the on phase.
	o.set("s1", "alert")
	g.refresh()
	if g.tone(1) != "alert" || g.clk.Pending() != 1 {
		t.Fatalf("join: %q, pending %d", g.tone(1), g.clk.Pending())
	}
	draws := g.s.keyDraws[2]
	g.advance(250 * time.Millisecond)
	if g.tone(0) != "idle" || g.tone(1) != "idle" {
		t.Errorf("off: %q %q", g.tone(0), g.tone(1))
	}
	g.advance(500 * time.Millisecond)
	if g.tone(0) != "alert" || g.tone(1) != "alert" {
		t.Errorf("on: %q %q", g.tone(0), g.tone(1))
	}
	// The key that does not blink is not sent again.
	if g.tone(2) != "alert" || g.s.keyDraws[2] != draws {
		t.Errorf("key 2: %q, %d draws", g.tone(2), g.s.keyDraws[2]-draws)
	}
}

func TestThemeSetsTheBlinkRate(t *testing.T) {
	cfg := `{"theme": {"blink": {"on": 800, "off": 200}}, "keys": [
		{"label": "A", "status": ["s0"], "states": {"alert": {"tone": "alert", "blink": true}}}]}`
	g, _ := newBlinkRig(t, cfg, map[string]string{"s0": "alert"})
	g.advance(799 * time.Millisecond)
	if g.tone(0) != "alert" {
		t.Errorf("off before 800 ms")
	}
	g.advance(time.Millisecond)
	if g.tone(0) != "idle" {
		t.Errorf("not off at 800 ms")
	}
	g.advance(200 * time.Millisecond)
	if g.tone(0) != "alert" {
		t.Errorf("not on after 200 ms off")
	}
}

func TestBlinkStopsWhileTheDeckSleeps(t *testing.T) {
	g, _ := newBlinkRig(t, `{"sleep": {}, `+blinkConfig[1:], map[string]string{"s0": "alert"})
	g.advance(500 * time.Millisecond)
	if g.tone(0) != "idle" {
		t.Fatal("no off phase")
	}
	g.display(true)
	// The key shows its state, and no timer runs.
	if g.tone(0) != "alert" || g.clk.Pending() != 0 {
		t.Fatalf("asleep: %q, pending %d", g.tone(0), g.clk.Pending())
	}
	draws := g.s.keyDraws[0]
	g.advance(5 * time.Second)
	if g.s.keyDraws[0] != draws || !g.s.sleeping() {
		t.Errorf("drew %d times while asleep, asleep %v", g.s.keyDraws[0]-draws, g.s.sleeping())
	}
	g.display(false)
	if g.clk.Pending() != 1 {
		t.Fatalf("no blink after the wake: %d", g.clk.Pending())
	}
	g.advance(500 * time.Millisecond)
	if g.tone(0) != "idle" {
		t.Errorf("no off phase after the wake")
	}
}

func TestBlinkStopsAtStop(t *testing.T) {
	g, _ := newBlinkRig(t, blinkConfig, map[string]string{"s0": "alert"})
	g.e.Stop()
	if g.clk.Pending() != 0 {
		t.Errorf("pending %d", g.clk.Pending())
	}
}

func TestModeTunesTheBlinkLive(t *testing.T) {
	g, _ := newBlinkRig(t, blinkConfig, map[string]string{"s0": "alert"})
	g.chord()
	if !g.inMode() {
		t.Fatal("no mode")
	}
	g.pick(t, "Blink", "On time")
	if v := g.value(); v.Value != "500ms" || v.Range != "100ms – 2000ms" {
		t.Errorf("value %+v", v)
	}
	// The key blinks in the mode, at the rate that the mode shows.
	g.turnDial(2, 6) // 800 ms
	g.advance(799 * time.Millisecond)
	if g.tone(0) != "alert" {
		t.Errorf("off before 800 ms")
	}
	g.advance(time.Millisecond)
	if g.tone(0) != "idle" {
		t.Errorf("not off at 800 ms")
	}
	g.pick(t, "Blink", "Off time")
	g.turnDial(2, -4) // 300 ms; the off phase starts again
	g.advance(299 * time.Millisecond)
	if g.tone(0) != "idle" {
		t.Errorf("on before 300 ms")
	}
	g.advance(time.Millisecond)
	if g.tone(0) != "alert" {
		t.Errorf("not on at 300 ms")
	}
	// The test pattern stops the blink.
	g.pick(t, "Key area", "Test pattern")
	g.pressDial(2)
	if n := g.clk.Pending(); n != 1 { // the idle timer of the mode only
		t.Errorf("pending %d with the test pattern", n)
	}
	g.pressDial(2)
	g.chord()
	if g.inMode() {
		t.Fatal("still in the mode")
	}
	if b := g.e.look.Theme.Blink; b.On != 800 || b.Off != 300 {
		t.Errorf("saved %+v", b)
	}
	if g.clk.Pending() != 1 {
		t.Errorf("no blink after the mode: %d", g.clk.Pending())
	}
}
