package engine

import "testing"

// firstConfig has a key whose status is the first rule that matches:
// "live" from the input, else the power. A second key shares it.
const firstConfig = `{"keys": [
	{"label": "Sky", "refresh": ["audio"], "status": {"first": [{"cmd": ["live"], "when": ["live"]}, {"cmd": ["power"]}]},
		"states": {"live": {"sub": "LIVE"}, "on": {"sub": "ON"}, "standby": {"sub": "ASLEEP"}}},
	{"label": "Twin", "status": {"first": [{"cmd": ["live"], "when": ["live"]}, {"cmd": ["power"]}]},
		"states": {"live": {"sub": "LIVE"}, "on": {"sub": "ON"}}}]}`

func TestFirstStatusTakesTheFirstRuleThatMatches(t *testing.T) {
	g, o := newBlinkRig(t, firstConfig, map[string]string{"live": "idle", "power": "standby\nname=Sky Q"})
	if f := g.face(0); f.Sub != "ASLEEP" {
		t.Fatalf("standby: %+v", f)
	}
	o.set("power", "on")
	g.refresh()
	if f := g.face(0); f.Sub != "ON" {
		t.Fatalf("on: %+v", f)
	}
	o.set("live", "live")
	g.refresh()
	if f, twin := g.face(0), g.face(1); f.Sub != "LIVE" || twin.Sub != "LIVE" {
		t.Fatalf("live: %+v %+v", f, twin)
	}
	// The two keys share one binding, and each source runs once a
	// refresh.
	n := 0
	for _, c := range g.r.took() {
		if c == "live" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("live ran %d times, want 3", n)
	}
}
