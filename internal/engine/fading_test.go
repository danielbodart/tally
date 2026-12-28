package engine

import (
	"errors"
	"math"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

// newFadeRig is a camera key with the power on, the ATEM in state s and
// a fake ATEM that only counts the toggles: the test moves its state.
func newFadeRig(t *testing.T, s provider.FadeState, sub string) *rig {
	t.Helper()
	g, _ := newCameraRig(t, true)
	g.fade.mu.Lock()
	g.fade.manual = true
	g.fade.mu.Unlock()
	g.fadeTo(t, s, sub)
	return g
}

func (g *rig) tap(i int) {
	g.keyDown(i)
	g.advance(ms(80))
	g.keyUp(i)
}

// frames sends the status of a fade that runs, and waits for the key to
// take it.
func (g *rig) frames(t *testing.T, remaining, rate int) {
	t.Helper()
	g.e.post(func() {
		g.e.keys[0].(*cameraKey).fadeStatus(provider.FadeStatus{State: provider.FadeTransition, Remaining: remaining, Rate: rate})
	})
	g.settle()
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// checkFading checks a face of a fade: the word FADING on the idle face,
// the ring in the tone of the target, no badge and no words of a hold.
func checkFading(t *testing.T, f view.Face, ring, icon string, hold float64) {
	t.Helper()
	if f.Sub != "Fading" || f.Tone != "idle" || f.RingTone != ring || f.Badge != view.BadgeNone ||
		f.Icon != config.BuiltinIcon(icon) || !near(f.Hold, hold) || f.Warn || f.Blink {
		t.Errorf("fading face %+v, want ring %q icon %q hold %v", f, ring, icon, hold)
	}
}

// To black: the face shows at once on the release, the ring laps until
// the ATEM starts, then follows the frames, then FTB.
func TestFadeToBlack(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.tap(0)
	checkFading(t, g.face(0), "alert", "camera-off", minRingTest)
	if g.fade.toggles != 1 {
		t.Fatalf("%d toggles", g.fade.toggles)
	}
	g.advance(ms(200))
	checkFading(t, g.face(0), "alert", "camera-off", 0.2)
	// The fade starts: the ring goes back to the top, then follows the
	// frames.
	g.frames(t, 25, 25)
	checkFading(t, g.face(0), "alert", "camera-off", minRingTest)
	g.frames(t, 18, 25)
	g.advance(frameEvery)
	checkFading(t, g.face(0), "alert", "camera-off", 0.28)
	g.frames(t, 5, 25)
	g.advance(frameEvery)
	checkFading(t, g.face(0), "alert", "camera-off", 0.8)
	g.fadeTo(t, provider.FadeBlack, "FTB")
	if f := g.face(0); f.Hold != 0 || f.RingTone != "" || f.Tone != "alert" || !f.Blink {
		t.Errorf("ftb %+v", f)
	}
	// No FAILED after the fade.
	g.advance(ms(3000))
	if f := g.face(0); f.Warn || f.Sub != "FTB" {
		t.Errorf("after the fade %+v", f)
	}
}

// minRingTest is status.minRing: the faint track at the start.
const minRingTest = 0.0001

// To live: the ring has the colour of READY, or of LIVE when a program
// uses the camera.
func TestFadeToLive(t *testing.T) {
	g := newFadeRig(t, provider.FadeBlack, "FTB")
	g.tap(0)
	checkFading(t, g.face(0), "on", "camera", minRingTest)
	g.frames(t, 10, 20)
	g.e.Camera("ATEM Mini Pro", provider.CameraUse{On: true, App: "zoom"})
	g.settle()
	checkFading(t, g.face(0), "active", "camera", 0.5)
	g.fadeTo(t, provider.FadeLive, "zoom")
	if f := g.face(0); f.Hold != 0 || f.RingTone != "" || f.Tone != "active" {
		t.Errorf("live %+v", f)
	}
}

// With no rate, the ring laps from the start of the fade, and starts
// again at the top after each lap.
func TestFadeLapsWithNoRate(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.tap(0)
	g.advance(ms(80))
	g.frames(t, 10, 0)
	g.advance(ms(960))
	checkFading(t, g.face(0), "alert", "camera-off", 0.96)
	g.advance(ms(80))
	checkFading(t, g.face(0), "alert", "camera-off", 0.04)
	if g.face(0).Warn {
		t.Error("a fade that runs warned")
	}
}

// A fade from the ATEM's own button shows the same, with the direction
// from the state before.
func TestFadeFromTheATEMButton(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.fade.send(provider.FadeStatus{State: provider.FadeTransition, Remaining: 15, Rate: 25})
	g.waitFor(t, "fading", func() bool { return g.face(0).Sub == "Fading" })
	checkFading(t, g.face(0), "alert", "camera-off", 0.4)
	g.fadeTo(t, provider.FadeBlack, "FTB")
	g.fade.send(provider.FadeStatus{State: provider.FadeTransition, Remaining: 25, Rate: 25})
	g.waitFor(t, "fading", func() bool { return g.face(0).Sub == "Fading" })
	checkFading(t, g.face(0), "on", "camera", minRingTest)
	// No FAILED: no tap waits for the fade.
	g.advance(ms(2000))
	if f := g.face(0); f.Warn || f.Sub != "Fading" {
		t.Errorf("%+v", f)
	}
	g.fadeTo(t, provider.FadeLive, "Ready")
	if g.fade.toggles != 0 {
		t.Errorf("%d toggles", g.fade.toggles)
	}
}

// When no fade starts within 1 s of the tap, the key shows FAILED for
// 1.5 s, then the real state.
func TestFadeFails(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.tap(0)
	g.advance(ms(960))
	checkFading(t, g.face(0), "alert", "camera-off", 0.96)
	g.advance(ms(40))
	if f := g.face(0); !f.Warn || f.Sub != "Ready" || f.Hold != 0 {
		t.Errorf("at 1 s %+v", f)
	}
	g.advance(ms(1460))
	if !g.face(0).Warn {
		t.Error("the warning went before 1.5 s")
	}
	g.advance(ms(40))
	if f := g.face(0); f.Warn || f.Sub != "Ready" {
		t.Errorf("after the warning %+v", f)
	}
	// A late fade still shows.
	g.frames(t, 20, 25)
	checkFading(t, g.face(0), "alert", "camera-off", 0.2)
}

// A failed toggle stops the fade at once and warns.
func TestFadeToggleFails(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.fade.mu.Lock()
	g.fade.err = errors.New("atem h: connection lost")
	g.fade.mu.Unlock()
	g.tap(0)
	g.waitFor(t, "warn", func() bool { return g.face(0).Warn })
	if f := g.face(0); f.Sub != "Ready" || f.Hold != 0 {
		t.Errorf("%+v", f)
	}
}

// The frames of the ATEM draw the key at most once in frameEvery.
func TestFadeRedrawCap(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.frames(t, 25, 25) // the start: one draw
	before := g.s.keyDraws[0]
	g.e.post(func() {
		c := g.e.keys[0].(*cameraKey)
		for r := 24; r > 4; r-- {
			c.fadeStatus(provider.FadeStatus{State: provider.FadeTransition, Remaining: r, Rate: 25})
		}
	})
	g.settle()
	if n := g.s.keyDraws[0] - before; n != 0 {
		t.Errorf("20 frames drew %d times", n)
	}
	g.advance(frameEvery)
	if n := g.s.keyDraws[0] - before; n != 1 {
		t.Errorf("one tick drew %d times", n)
	}
	checkFading(t, g.face(0), "alert", "camera-off", 0.8)
}

// A tap while a fade runs does nothing.
func TestFadeTapWhileFading(t *testing.T) {
	g := newFadeRig(t, provider.FadeLive, "Ready")
	g.tap(0)
	g.tap(0)
	if g.fade.toggles != 1 {
		t.Errorf("%d toggles", g.fade.toggles)
	}
}

// The faces of a fade come from the state "fading" of the config, and
// the ring from the target state's tone.
func TestFadeFaceFromTheConfig(t *testing.T) {
	g := newRig(t, `{"keys": [{"kind": "camera", "host": "h",
		"power": {"on": ["studio", "on"], "off": ["studio", "off"], "status": ["studio", "status"]},
		"states": {"fading": {"sub": "Wait", "icon": "camera", "tone": "dim"}, "ftb": {"tone": "pending"}}}]}`,
		(&plug{on: true}).answers())
	g.e.Start()
	g.settle()
	g.fadeTo(t, provider.FadeLive, "Ready")
	g.fade.send(provider.FadeStatus{State: provider.FadeTransition, Remaining: 25, Rate: 25})
	g.waitFor(t, "fading", func() bool { return g.face(0).Sub == "Wait" })
	if f := g.face(0); f.Tone != "dim" || f.RingTone != "pending" || f.Icon != config.BuiltinIcon("camera") {
		t.Errorf("%+v", f)
	}
}
