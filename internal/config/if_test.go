package config

import (
	"reflect"
	"testing"

	"github.com/danielbodart/tally/internal/core"
)

func TestIfAction(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"press": {"if": {"source": {"cmd": ["st"]}, "not": ["on", "warming"]},
		"then": ["wake"], "else": {"then": [["a"], ["b"]]}}},
		{"press": {"if": {"source": "page", "state": "tv"}, "then": {"action": "page.show", "args": ["base"]}}}]}`)
	a := *cfg.Keys[0].(*CommandKey).Press
	want := core.Test{Source: core.SourceRef{Name: core.ExecSource, Args: []string{"st"}}, States: []string{"on", "warming"}, Not: true}
	if a.Name != core.If || !reflect.DeepEqual(a.Test, want) || len(a.Steps) != 2 || a.Steps[1].Name != core.Then {
		t.Fatalf("if %+v", a)
	}
	b := *cfg.Keys[1].(*CommandKey).Press
	if b.Test.Not || !reflect.DeepEqual(b.Test.States, []string{"tv"}) || len(b.Steps) != 1 {
		t.Fatalf("if %+v", b)
	}
}

func TestIfRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"press": {"if": {"source": "page", "state": "tv"}}}]}`, `config.keys[0].press: needs "then": the action to run if the test holds`},
		{`{"keys": [{"press": {"if": {"source": "page"}, "then": ["a"]}}]}`, `config.keys[0].press.if: needs "source", and "state" or "not"`},
		{`{"keys": [{"press": {"if": {"source": "page", "state": "a", "not": "b"}, "then": ["a"]}}]}`, `config.keys[0].press.if: needs "source", and "state" or "not"`},
		{`{"keys": [{"press": {"if": {"source": "page", "state": 1}, "then": ["a"]}}]}`, `config.keys[0].press.if.state: must be a state name or a non-empty list of state names`},
		{`{"keys": [{"press": {"if": {"source": "nope", "state": "a"}, "then": ["a"]}}]}`, `config.keys[0].press.if.source: unknown source "nope"; no module of this tally gives it`},
		{`{"keys": [{"press": {"if": {"source": "page", "state": "a"}, "then": {"action": "page.show", "args": ["x"]}}}]}`, `config.keys[0].press.then.args: no page has the id "x"`},
		{`{"keys": [{"press": {"action": "if"}}]}`, `config.keys[0].press.action: "if" is a composite action: use {"if": ...}`},
	} {
		_, err := parseText(c.text)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}
