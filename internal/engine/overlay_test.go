package engine

import (
	"testing"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

// tagModule gives the source "<name>.tag", which the test sets, and an
// overlay on each slot of its list: the key's sub and the panel's label
// get the tag, after the overlays of the modules before it.
type tagModule struct {
	name  string
	slots []string
	emit  *func(state.State)
}

func (m tagModule) Name() string { return m.name }
func (m tagModule) Section() module.Section {
	return module.Section{Key: m.name, Check: func(*jsonx.Object, module.CheckEnv) (any, error) { return nil, nil }}
}
func (m tagModule) Provides() module.Provides {
	return module.Provides{Sources: []string{m.name + ".tag"}}
}

func (m tagModule) Mount(h module.Host, _ any) func() {
	h.Source(m.name+".tag", tagSource{m.emit})
	ref := core.SourceRef{Name: m.name + ".tag"}
	tag := func(c module.Ctx) string {
		s, _ := c.Get(ref)
		return m.name + "=" + s.Name
	}
	for _, slot := range m.slots {
		h.Overlay(slot, module.Overlay{
			Follows: []core.SourceRef{ref, ref},
			Key:     func(f view.Face, c module.Ctx) view.Face { f.Sub += " " + tag(c) + "/" + c.State.Name; return f },
			Panel:   func(p view.Panel, c module.Ctx) view.Panel { p.Level.Label += " " + tag(c); return p },
		})
	}
	return nil
}

type tagSource struct{ emit *func(state.State) }

func (s tagSource) Open(_ core.Env, emit func(state.State)) core.Handle {
	*s.emit = emit
	return nopHandle{}
}

// The overlays of a slot apply in the order of the wiring, on the face
// of its state, and an emit of a source that they follow draws the slot
// once.
func TestOverlaysApplyInOrderAndFollowTheirSources(t *testing.T) {
	var emitA, emitB func(state.State)
	cfg := `{"a": {}, "b": {}, "keys": [{"id": "k", "label": "K", "sub": "S", "status": ["st"]}, {"label": "Other"}],
		"dials": [{"id": "d", "panel": {"kind": "level", "label": "D"}}]}`
	var g *rig
	g = newRig(t, cfg, map[string]func([]string) command.Output{"st": out("live\n")}, func(d *rigSetup) {
		mods, err := module.NewRegistry(command.New(command.Options{Run: func(argv []string) command.Output { return g.run(argv) }}),
			tagModule{"a", []string{"k", "d"}, &emitA}, tagModule{"b", []string{"k"}, &emitB})
		if err != nil {
			t.Fatal(err)
		}
		d.Modules = mods
	})
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Sub != "S a=/live b=/live" {
		t.Errorf("face %q", f.Sub)
	}
	if p := g.s.panel(0); p.Level.Label != "D a=" {
		t.Errorf("panel %q", p.Level.Label)
	}
	before := g.s.keyDrawsOf(0)
	emitA(state.New("x"))
	g.settle()
	if f := g.face(0); f.Sub != "S a=x/live b=/live" {
		t.Errorf("face after a %q", f.Sub)
	}
	if n := g.s.keyDrawsOf(0) - before; n != 1 {
		t.Errorf("the emit drew key 0 %d times, want 1", n)
	}
	if p := g.s.panel(0); p.Level.Label != "D a=x" {
		t.Errorf("panel after a %q", p.Level.Label)
	}
	if f := g.face(1); f.Label != "Other" || f.Sub != "" {
		t.Errorf("a key with no overlay: %+v", f)
	}
}

func (s *fakeSurface) keyDrawsOf(i int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyDraws[i]
}
