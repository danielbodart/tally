package module_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/module/modtest"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

type named string

func (n named) Name() string            { return string(n) }
func (n named) Section() module.Section { return module.Section{} }
func (n named) Provides() module.Provides {
	return module.Provides{Sources: []string{string(n) + ".x"}}
}
func (n named) Mount(module.Host, any) (stop func()) { return nil }

func TestRegistry(t *testing.T) {
	r, err := module.NewRegistry(named("command"), named("denon"), named("audio"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	// Only a name that a module provides counts: no guess from a prefix.
	for _, m := range r.Used(map[string]bool{"denon.x": true, "command.x": true, "deno": true, "audio.y": true}) {
		got = append(got, m.Name())
	}
	if !slices.Equal(got, []string{"command", "denon"}) {
		t.Errorf("used %v", got)
	}
	if !r.HasSource("audio.x") || r.HasSource("audio.y") || r.HasAction("audio.x") || r.HasTopic("audio.x") {
		t.Error("HasSource, HasAction or HasTopic is wrong")
	}
	if _, ok := r.Lookup("audio"); !ok {
		t.Error("no audio")
	}
	if _, err := module.NewRegistry(named("a"), named("a")); err == nil {
		t.Error("two modules with one name")
	}
	if _, err := module.NewRegistry(named("")); err == nil {
		t.Error("a module with no name")
	}
	var none *module.Registry
	if none.Used(map[string]bool{"a": true}) != nil || len(none.Modules()) != 0 {
		t.Error("a nil registry has no modules")
	}
}

// Events fires its topic for each event, from the mount to the stop.
func TestEvents(t *testing.T) {
	h := modtest.New(t0)
	defer h.Close()
	ch := make(chan struct{})
	var ctx context.Context
	m := module.Events("audio", func(c context.Context) <-chan struct{} { ctx = c; return ch })
	if m.Name() != "audio" {
		t.Errorf("name %q", m.Name())
	}
	h.Mount(m, nil)
	ch <- struct{}{}
	ch <- struct{}{}
	h.Settle()
	var fires []string
	h.OnLoop(func() { fires = h.Fires() })
	if len(fires) > 2 || len(fires) == 0 {
		// The second event can still be on its way; the first is on the
		// loop, as the reader sends it before it takes the next.
		t.Errorf("fires %v", fires)
	}
	h.Close()
	<-ctx.Done()
}
