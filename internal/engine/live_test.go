package engine

import (
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/modules/command"
)

// While a press switches to a source, no other source becomes live on the
// way. The end of the press shows the true state, also after a failure.
func TestLiveWhileAPressSwitches(t *testing.T) {
	key := func(id string) string {
		return `{"id": "` + id + `", "status": {"source": "display"},
			"press": {"wait": {"source": "display", "state": "` + id + `", "timeout": "5s"}},
			"states": {"` + id + `": {"sub": "LIVE"}, "default": {"sub": "READY"}}}`
	}
	src := func(id string) string {
		return `"` + id + `": {"label": "` + id + `", "when": {"source": {"source": "key", "args": ["` + id + `"]}, "state": "` + id + `"},
			"controls": [{"name": "Main", "blocks": [{"label": "X", "press": ["x"]}]}]}`
	}
	g := newRig(t, `{"keys": [`+key("a")+`, `+key("b")+`], "strip": {"sources": {`+src("a")+`, `+src("b")+`}}}`,
		map[string]func([]string) command.Output{"*": out("")})
	g.e.Start()
	g.settle()
	check := func(when, a, b string, live int) {
		t.Helper()
		got := [2]string{}
		n := 0
		g.e.post(func() {
			for i, k := range g.e.keys {
				got[i] = k.face(0).Sub
			}
			n = g.e.live.src
		})
		g.settle()
		if got != [2]string{a, b} || n != live {
			t.Errorf("%s: keys %q, live source %d; want %q %q, %d", when, got, n, a, b, live)
		}
	}
	at := func(s string) { g.screen.set(s); g.settle() }

	at("b")
	check("b is live", "READY", "LIVE", 1)
	pressKey(g, 0)
	check("b is live before the press", "READY", "LIVE", 1)
	at("off")
	check("b goes off", "READY", "READY", -1)
	at("b")
	check("b is on the way", "READY", "READY", -1)
	at("a")
	check("the press ended", "LIVE", "READY", 0)

	at("off")
	pressKey(g, 0)
	at("b")
	check("b is on the way again", "READY", "READY", -1)
	g.advance(5 * time.Second)
	check("the press failed", "READY", "LIVE", 1)

	at("off")
	pressKey(g, 0)
	at("b")
	pressKey(g, 1)
	check("b is pressed", "READY", "LIVE", 1)
}
