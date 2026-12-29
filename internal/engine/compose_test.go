package engine

import (
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/state"
)

// pushSource is a source that the test sets.
type pushSource struct {
	mu   sync.Mutex
	emit func(state.State)
}

func (p *pushSource) Open(_ core.Env, emit func(state.State)) core.Handle {
	p.mu.Lock()
	p.emit = emit
	p.mu.Unlock()
	return nopHandle{}
}

func (p *pushSource) set(s state.State) {
	p.mu.Lock()
	emit := p.emit
	p.mu.Unlock()
	emit(s)
}

type nopHandle struct{}

func (nopHandle) Refresh(done func()) {
	if done != nil {
		done()
	}
}
func (nopHandle) Close() {}

// A composed action that waits for a source state, through the engine's
// own hooks: Settle returns while the wait is pending, in each shape,
// and a Settle after the state comes returns only when the result is on
// the loop.
func TestComposedWaitDoesNotHangSettle(t *testing.T) {
	waitOn := core.ActionRef{Name: core.WaitFor, Wait: core.Wait{Source: core.SourceRef{Name: "t.power"}, State: "on"}}
	ok := core.ExecRef([]string{"ok"})
	shapes := map[string]core.ActionRef{
		"all[wait, exec]": {Name: core.All, Steps: []core.ActionRef{waitOn, ok}},
		"then[all[wait]]": {Name: core.Then, Steps: []core.ActionRef{{Name: core.All, Steps: []core.ActionRef{waitOn}}, ok}},
		"all[all[wait]]":  {Name: core.All, Steps: []core.ActionRef{{Name: core.All, Steps: []core.ActionRef{waitOn}}}},
	}
	for name, ref := range shapes {
		t.Run(name, func(t *testing.T) {
			g := newRig(t, `{"keys": [{"label": "A", "press": ["a"]}]}`,
				map[string]func([]string) command.Output{"ok": out(""), "a": out("")})
			g.e.Start()
			g.settle()
			src := &pushSource{}
			var handled *core.Result
			g.e.post(func() {
				h := host{g.e}
				h.Source("t.power", src)
				h.Do(ref, func(r core.Result) { handled = &r })
			})
			g.settle() // must not hang: the wait is parked
			g.e.post(func() {
				if handled != nil {
					t.Error("handled before the state came")
				}
			})
			g.settle()
			src.set(state.New("on"))
			g.settle()
			done := make(chan *core.Result)
			g.e.post(func() { done <- handled })
			if r := <-done; r == nil || r.Code != 0 {
				t.Errorf("after the settle: %+v", r)
			}
		})
	}
}
