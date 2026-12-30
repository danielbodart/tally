package config

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/look/view"
)

// stripOf gives a config with one fallback source of the blocks.
func stripOf(blocks string) string {
	return `{"strip": {"sources": {"idle": {"controls": [{"name": "Main", "blocks": [` + blocks + `]}]}}}}`
}

const tapCmd = `"press": ["tap"]`

func TestStripBlocksFillTheGridFromTheLeft(t *testing.T) {
	c := mustParse(t, stripOf(`{"kind": "controls", "span": 2}, {"label": "A", `+tapCmd+`},
		{"label": "B", `+tapCmd+`}, {"kind": "cycle", "span": 4, "status": ["mode"], "values": ["X", {"value": "Y", "label": "Why"}], `+tapCmd+`}`))
	if c.Strip == nil || c.Strip.Change != ChangeSlide {
		t.Fatalf("strip %+v", c.Strip)
	}
	b := c.Strip.Sources[0].Controls[0].Blocks
	want := []struct {
		kind        view.BlockKind
		start, span int
	}{{view.BlockControls, 0, 2}, {view.BlockButton, 2, 1}, {view.BlockButton, 3, 1}, {view.BlockCycle, 4, 4}}
	for i, w := range want {
		if b[i].Kind != w.kind || b[i].Start != w.start || b[i].Span != w.span {
			t.Errorf("block %d: %+v, want %+v", i, b[i], w)
		}
	}
	if v := b[3].Values; len(v) != 2 || v[0].Label != "X" || v[1].Label != "Why" || v[1].Value != "Y" {
		t.Errorf("values %+v", v)
	}
}

func TestStripRefusesBadLayouts(t *testing.T) {
	cases := map[string]struct{ text, want string }{
		"span 3": {stripOf(`{"label": "A", "span": 3, ` + tapCmd + `}`), "must be 1, 2, 4 or 6 units"},
		"off the edge": {stripOf(`{"label": "A", ` + tapCmd + `}, {"label": "B", "span": 2, ` + tapCmd + `}`),
			"must start at the edge of a dial"},
		"too wide": {stripOf(`{"label": "A", "span": 6, ` + tapCmd + `}, {"label": "B", "span": 4, ` + tapCmd + `}`),
			"the blocks need 10 units; the strip has 8"},
		"unknown kind":           {stripOf(`{"kind": "slider"}`), `must be "controls"`},
		"button no press":        {stripOf(`{"label": "A"}`), `needs "press"`},
		"cycle no status":        {stripOf(`{"kind": "cycle", "values": ["A", "B"], ` + tapCmd + `}`), `needs "status"`},
		"one value":              {stripOf(`{"kind": "choice", "values": ["A"], ` + tapCmd + `}`), "2 to 6 values"},
		"text field on a button": {stripOf(`{"label": "A", "text": "x", ` + tapCmd + `}`), "unknown field"},
		"bad change":             {`{"strip": {"change": "fade", "sources": {"idle": {"controls": [{"blocks": [{"label": "A", ` + tapCmd + `}]}]}}}}`, `"slide" or "none"`},
		"no sources":             {`{"strip": {"sources": {}}}`, "must be an object from a source id"},
		"when no state":          {`{"strip": {"sources": {"a": {"when": {"source": ["x"]}, "controls": [{"blocks": [{"label": "A", ` + tapCmd + `}]}]}}}}`, `needs "source" and "state"`},
	}
	for name, tc := range cases {
		_, err := parseText(tc.text)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// A note on a block or on controls is free text for the reader of the
// config: the parser takes it and keeps nothing.
func TestStripNotes(t *testing.T) {
	mustParse(t, `{"strip": {"sources": {"idle": {"controls": [{"name": "Main", "note": "not tested",
		"blocks": [{"label": "A", "note": "untested key", `+tapCmd+`}]}]}}}}`)
}

func TestDialBigAndListItems(t *testing.T) {
	c := mustParse(t, `{"dials": [{"list": {"source": ["inputs"], "items": [{"value": "SAT", "label": "Sky"}, {"value": "BD"}],
		"select": ["pick", "{value}"]}, "big": {"holdMs": 1500, "hint": "Push: select"}}]}`)
	d := c.Dials[0]
	if d.Big == nil || d.Big.Hold != 1500 || d.Big.Hint != "Push: select" {
		t.Errorf("big %+v", d.Big)
	}
	if it := d.List.Items; len(it) != 2 || it[0].Label != "Sky" || it[1].Label != "BD" {
		t.Errorf("items %+v", it)
	}
	c = mustParse(t, `{"dials": [{"panel": {"kind": "level", "label": "Volume"}, "status": ["vol"], "turn": ["v"], "big": {}}]}`)
	if c.Dials[0].Big.Hold != DefaultHold {
		t.Errorf("default hold %d", c.Dials[0].Big.Hold)
	}
	for _, text := range []string{
		`{"dials": [{"turn": ["v"], "big": {}}]}`,
		`{"dials": [{"panel": {"kind": "level", "label": "V"}, "status": ["vol"], "turn": ["v"], "big": {"holdMs": 100}}]}`,
	} {
		if _, err := parseText(text); err == nil {
			t.Errorf("%s: no error", text)
		}
	}
}

func TestKeyTitle(t *testing.T) {
	c := mustParse(t, `{"keys": [{"icon": "power", "title": "All off · Pi stays on", "press": ["off"]}]}`)
	if c.Keys[0].(*CommandKey).Title != "All off · Pi stays on" {
		t.Errorf("key %+v", c.Keys[0])
	}
}
