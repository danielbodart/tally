package config

import "testing"

func TestPages(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"label": "A"}], "pages": {"tv": {
		"when": {"source": {"cmd": ["st"]}, "state": "on"},
		"keys": [null, {"id": "up", "label": "Up", "press": ["up"]}],
		"dials": [{"press": ["x"]}]}}}`)
	if len(cfg.Pages) != 1 {
		t.Fatalf("pages %+v", cfg.Pages)
	}
	p := cfg.Pages[0]
	if p.ID != "tv" || p.Keys[0] != nil || p.Keys[1] == nil || p.Dials[0] == nil || p.When.State != "on" {
		t.Fatalf("page %+v", p)
	}
	if cfg.PageKeySlot(0, 1) != "up" || cfg.PageKeySlot(0, 2) != "tv key 2" || cfg.PageDialSlot(0, 0) != "tv dial 0" {
		t.Errorf("slots %q %q %q", cfg.PageKeySlot(0, 1), cfg.PageKeySlot(0, 2), cfg.PageDialSlot(0, 0))
	}
	if !cfg.Names()["exec"] {
		t.Error("the page's names are not names of the config")
	}
}

func TestPageRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"pages": {"base": {}}}`, `config.pages.base: "base" is the name of the config's own keys and dials; use another id`},
		{`{"pages": {"a b": {}}}`, `config.pages.a b: must be letters, digits, _, . or -, such as "sky"`},
		{`{"pages": {"tv": {"when": {"state": "on"}}}}`, `config.pages.tv.when: needs "source" and "state": the page shows while that source has that state, such as {"source": "denon.input", "state": "SAT/CBL"}`},
		{`{"keys": [{"press": {"action": "page.show", "args": ["nope"]}}]}`, `config.keys[0].press.args: no page has the id "nope"`},
		{`{"keys": [{"id": "a"}], "pages": {"tv": {"keys": [{"id": "a"}]}}}`, `config.pages.tv.keys[0].id: "a" is the id of keys[0] too; each id must be unique`},
		{`{"pages": {"tv": {"keys": [{"press": {"then": [{"action": "page.show"}]}}]}}}`, `config.pages.tv.keys[0].press.then[0].args: needs one argument: the id of a page`},
	} {
		_, err := parseText(c.text)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}
