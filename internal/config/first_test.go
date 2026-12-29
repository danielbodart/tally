package config

import (
	"reflect"
	"testing"

	"github.com/danielbodart/tally/internal/panel"
)

func TestFirstStatus(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"id": "sky", "status": {"first": [{"cmd": ["live"], "when": ["live"]}, ["power"]]}}]}`)
	s := cfg.Keys[0].(*CommandKey).Status
	if !s.IsSet() || s.Name != FirstStatus || len(s.First) != 2 {
		t.Fatalf("status %+v", s)
	}
	if r := s.First[0]; r.Name != "exec" || !reflect.DeepEqual(r.Args, []string{"live"}) || !reflect.DeepEqual(r.When, []string{"live"}) {
		t.Errorf("rule 0 %+v", r)
	}
	if r := s.First[1]; r.When != nil || !reflect.DeepEqual(r.Args, []string{"power"}) {
		t.Errorf("rule 1 %+v", r)
	}
	if names := cfg.Names(); !names["exec"] || names[FirstStatus] {
		t.Errorf("names %v", names)
	}
	if _, ok := keyStatus(cfg, "sky"); ok {
		t.Error("a first status is not the source of a key")
	}
}

func TestFirstStatusRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"status": {"first": [["a"]]}}]}`, `config.keys[0].status.first: must be a list of two rules or more, such as [{"source": "a", "when": ["live"]}, {"source": "b"}]`},
		{`{"keys": [{"status": {"first": [["a"], ["b"]]}}]}`, `config.keys[0].status.first[0]: needs "when": the state names that match; only the last rule has no "when"`},
		{`{"keys": [{"status": {"first": [{"cmd": ["a"], "when": ["x"]}, {"cmd": ["b"], "when": ["y"]}]}}]}`, `config.keys[0].status.first[1].when: the last rule has no "when": it gives the state when no rule before it matches`},
		{`{"keys": [{"status": {"first": [{"cmd": ["a"], "when": "x"}, ["b"]]}}]}`, `config.keys[0].status.first[0].when: must be a non-empty list of strings, e.g. ["playerctl", "next"]`},
		{`{"keys": [{"status": {"first": [{"cmd": ["a"], "when": ["x"], "x": 1}, ["b"]]}}]}`, `config.keys[0].status.first[0].x: unknown field; expected one of source, args, cmd, when`},
		{`{"keys": [{"status": {"first": [["a"], ["b"]], "x": 1}}]}`, `config.keys[0].status.x: unknown field; expected one of first`},
	} {
		_, err := parseText(c.text)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}

func TestTextPanel(t *testing.T) {
	cfg := mustParse(t, `{"dials": [{"press": ["x"], "panel": {"kind": "text", "label": "Inputs", "text": "Back", "hint": "Push"}}]}`)
	p := cfg.Dials[0].Panel
	if p.Kind != panel.Text || p.Label != "Inputs" || p.Text != "Back" || p.Hint != "Push" {
		t.Fatalf("panel %+v", p)
	}
}
