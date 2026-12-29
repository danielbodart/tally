package config

import (
	"testing"

	"github.com/danielbodart/tally/internal/panel"
)

func TestListDial(t *testing.T) {
	cfg := mustParse(t, `{"dials": [{"list": {"source": {"cmd": ["inputs"]}, "label": "Input", "value": "code",
		"select": {"action": "exec", "args": ["pick", "{value}"]}}}]}`)
	d := cfg.Dials[0]
	if d.List == nil || d.Status.Name != "exec" || d.Panel.Kind != panel.List || d.Panel.Label != "Input" {
		t.Fatalf("dial %+v", d)
	}
	want := panel.ListSpec{ItemField: "label", ValueField: "code", CurrentField: "index"}
	if d.Panel.List != want {
		t.Errorf("fields %+v", d.Panel.List)
	}
	if !cfg.Names()["exec"] {
		t.Error("the select action is not a name of the config")
	}
}

func TestListDialRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"dials": [{"list": {"source": {"cmd": ["x"]}}}]}`, `config.dials[0].list: needs "source" and "select": the source of the items, and the action of a press, such as {"action": "denon.input", "args": ["{value}"]}`},
		{`{"dials": [{"press": ["x"], "list": {"source": {"cmd": ["x"]}, "select": ["y"]}}]}`, `config.dials[0].press: cannot be set with "list": a list dial turns its cursor, selects on a press and draws a list panel`},
		{`{"dials": [{"list": {"source": "nope", "select": ["y"]}}]}`, `config.dials[0].list.source: unknown source "nope"; no module of this tally gives it`},
		{`{"dials": [{"list": {"source": {"cmd": ["x"]}, "select": ["y"], "item": ""}}]}`, `config.dials[0].list.item: must be the name of a field of the source, such as "label"`},
	} {
		_, err := parseText(c.text)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}
