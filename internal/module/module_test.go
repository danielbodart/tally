package module_test

import (
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/module"
)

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
