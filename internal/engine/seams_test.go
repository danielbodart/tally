package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// hostModule keeps the Host that it gets, so that a test can call it,
// and runs mount at the mount.
type hostModule struct {
	h     *module.Host
	mount func(h module.Host)
}

func (hostModule) Name() string { return "probe" }
func (hostModule) Section() module.Section {
	return module.Section{Key: "probe", Check: func(*jsonx.Object, module.CheckEnv) (any, error) { return nil, nil }}
}
func (hostModule) Provides() module.Provides { return module.Provides{Topics: []string{"audio"}} }
func (m hostModule) Mount(h module.Host, _ any) func() {
	*m.h = h
	h.Topic("audio")
	if m.mount != nil {
		m.mount(h)
	}
	return nil
}

// newHostRig gives a rig with the command module and the probe module.
func newHostRig(t *testing.T, cfg string, answers map[string]func([]string) command.Output, mount func(module.Host)) (*rig, *module.Host) {
	t.Helper()
	var h module.Host
	var g *rig
	g = newRig(t, cfg, answers, func(d *rigSetup) {
		mods, err := module.NewRegistry(command.New(command.Options{Run: func(argv []string) command.Output { return g.run(argv) }}),
			hostModule{&h, mount})
		if err != nil {
			t.Fatal(err)
		}
		d.Modules = mods
	})
	g.e.Start()
	g.settle()
	return g, &h
}

// onLoop runs f on the loop and settles.
func (g *rig) onLoop(h module.Host, f func()) {
	h.Post(f)
	g.settle()
}

// A guard refuses a press: the press does nothing, the log tells the
// slot, the gesture and the reason, and the flash slot shows the
// refusal's face over its overlays for WarnFor. A dial's refusal can
// flash a key. A refusal with no face shows the failure face.
func TestAGuardRefusesAPress(t *testing.T) {
	cfg := `{"probe": {}, "keys": [{"id": "k", "label": "K", "press": ["p"], "status": ["s"]}, {"id": "other", "label": "O", "press": ["o"]}],
		"dials": [null, {"id": "d", "press": ["dp"], "panel": {"kind": "level", "label": "D"}}]}`
	refuse := true
	var flashed module.Ctx
	g, _ := newHostRig(t, cfg, map[string]func([]string) command.Output{"s": out("live\nx=1\n")}, func(h module.Host) {
		h.Guard("k", func(p module.Press) *module.Refusal {
			if !refuse || p.State.Name != "live" || p.Gesture != module.GesturePress {
				return nil
			}
			return &module.Refusal{Log: "not now", Face: func(f view.Face, c module.Ctx) view.Face {
				flashed = c
				f.Reason = "Not now"
				return f
			}}
		})
		h.Guard("d", func(module.Press) *module.Refusal { return &module.Refusal{Log: "no dial", FlashSlot: "other"} })
	})
	g.keyDown(0)
	if n := g.calls("p"); n != 0 {
		t.Errorf("a refused press ran %d times", n)
	}
	if f := g.face(0); f.Reason != "Not now" || f.Label != "K" || flashed.Slot != "k" || flashed.Selected != "live" || flashed.Base.Label != "K" {
		t.Errorf("the flash is %+v, ctx %+v", f, flashed)
	}
	g.advance(WarnFor * time.Millisecond)
	if f := g.face(0); f.Reason != "" {
		t.Errorf("after the flash: %+v", f)
	}
	g.feed(input.Event{Kind: input.DialDown, Index: 1})
	g.settle()
	if n := g.calls("dp"); n != 0 {
		t.Errorf("a refused dial press ran %d times", n)
	}
	if f := g.face(1); !f.Warn {
		t.Errorf("the dial's refusal did not flash key 1: %+v", f)
	}
	refuse = false
	g.keyDown(0)
	if n := g.calls("p"); n != 1 {
		t.Errorf("an allowed press ran %d times", n)
	}
	g.advance(WarnFor * time.Millisecond)
	want := []string{"k press: not now", "d press: no dial", "k press: p exited 127: not found"}
	if got := g.logs.all(); !slices.Equal(got, want) {
		t.Errorf("logs %q, want %q", got, want)
	}
}

// The source of a key gives the configured state that its status
// picks, with the fields, before the key draws. Refresh runs a source
// that two slots share once; Followers gives the slots of a topic;
// Redraw draws once; Listen hears a topic until its stop.
func TestTheHostSeamsOfTheHeadset(t *testing.T) {
	cfg := `{"probe": {}, "keys": [
		{"id": "a", "status": ["setup"], "states": {"A live": {"sub": "A"}, "default": {"sub": "Ready"}}, "refresh": ["audio"]},
		{"id": "b", "status": ["setup"], "refresh": ["audio"]}, {"id": "c", "status": ["c"]}],
		"dials": [{"id": "m", "status": ["setup"], "refresh": ["audio"], "panel": {"kind": "level", "label": "M"}}]}`
	setup := "A live"
	var seen []state.State
	g, hp := newHostRig(t, cfg, map[string]func([]string) command.Output{
		"setup": func([]string) command.Output { return command.Output{Stdout: setup + "\nn=1\n"} },
	}, func(h module.Host) {
		h.Watch(module.KeySource("a"), func(s state.State) { seen = append(seen, s) })
	})
	h := *hp
	if len(seen) == 0 || seen[len(seen)-1].Name != "A live" || seen[len(seen)-1].Values["n"] != "1" {
		t.Fatalf("the key source gave %+v", seen)
	}
	setup = "B live"
	before := g.calls("setup")
	g.onLoop(h, func() { h.Refresh("a", "b", "m") })
	if n := g.calls("setup") - before; n != 1 {
		t.Errorf("Refresh of three slots of one source ran it %d times", n)
	}
	if s := seen[len(seen)-1]; s.Name != "default" {
		t.Errorf("an unknown state gives %+v", s)
	}
	var followers []string
	g.onLoop(h, func() { followers = h.Followers("audio") })
	if !slices.Equal(followers, []string{"a", "b", "m"}) {
		t.Errorf("followers %q", followers)
	}
	n := g.s.keyDrawsOf(2)
	g.onLoop(h, func() { h.Redraw("c") })
	if d := g.s.keyDrawsOf(2) - n; d != 1 {
		t.Errorf("Redraw drew %d times", d)
	}
	heard := 0
	var stop func()
	g.onLoop(h, func() { stop = h.Listen("audio", func() { heard++ }) })
	g.t.fire("audio")
	g.settle()
	g.onLoop(h, stop)
	g.t.fire("audio")
	g.settle()
	if heard != 1 {
		t.Errorf("heard %d fires, want 1", heard)
	}
}
