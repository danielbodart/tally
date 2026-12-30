package config

import "testing"

func TestKeySourceRefusals(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"keys": [{"status": {"source": "key"}}]}`, `config.keys[0].status.args: the source "key" needs one argument: the id of a key, such as ["Sky"]`},
		{`{"keys": [{"status": {"source": "key", "args": ["B"]}}]}`, `config.keys[0].status.args: no key has the id "B"`},
		{`{"keys": [{"id": "B"}, {"status": {"source": "key", "args": ["B"]}}]}`, `config.keys[1].status.args: the key "B" has no status: it has no state to show`},
		{`{"keys": [{"id": "B", "status": {"source": "key", "args": ["B"]}}]}`, `config.keys[0].status.args: the key "B" shows the state of another key: use the source of that key`},
	} {
		_, err := parseText(c.text)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got  %v\n want %s", c.text, err, c.want)
		}
	}
}

// A list gives a status for the dot of some items.
func TestListLive(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"id": "A", "status": ["a"]}], "dials": [{"list": {"source": {"cmd": ["inputs"]}, "value": "code",
		"select": ["pick", "{value}"], "live": {"BD": {"source": "key", "args": ["A"]}, "DVD": ["ps"]}}}]}`)
	l := cfg.Dials[0].List
	if len(l.Live) != 2 || l.Live[0].Value != "BD" || l.Live[0].Status.Name != "key:A" || l.Live[1].Status.Name != "exec" {
		t.Fatalf("live %+v", l.Live)
	}
	if _, err := parseText(`{"dials": [{"list": {"source": {"cmd": ["x"]}, "select": ["y"], "live": []}}]}`); err == nil ||
		err.Error() != `config.dials[0].list.live: must be an object from the value of an item to a status, such as {"BD": {"source": "key", "args": ["Blu-ray"]}}` {
		t.Errorf("err %v", err)
	}
}
