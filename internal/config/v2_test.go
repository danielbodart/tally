package config

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
)

// The version is needed, and it must be 2.
func TestVersion(t *testing.T) {
	for text, want := range map[string]string{
		`{}`:               "config.version: missing; this tally needs 2",
		`{"version": 1}`:   "config.version: must be 2",
		`{"version": "2"}`: "config.version: must be 2",
		`{"version": 2.5}`: "config.version: must be 2",
		`{"version": 2}`:   "",
		`{"version": 2.0}`: "",
	} {
		_, err := Parse([]byte(text), testMods())
		if got := errText(err); !strings.HasPrefix(got, want) || (want == "") != (err == nil) {
			t.Errorf("%s: got %q, want %q...", text, got, want)
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// An id names a key or a dial in the log; it is unique.
func TestIDs(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"id": "mic", "status": ["s"]}, {"label": "x"}], "dials": [{"id": "vol"}]}`)
	if cfg.KeySlot(0) != "mic" || cfg.KeySlot(1) != "key 1" || cfg.DialSlot(0) != "vol" || cfg.DialSlot(1) != "dial 1" {
		t.Errorf("slots %q %q %q %q", cfg.KeySlot(0), cfg.KeySlot(1), cfg.DialSlot(0), cfg.DialSlot(1))
	}
	for text, want := range map[string]string{
		`{"keys": [{"id": "a"}, {"id": "a"}]}`:            `config.keys[1].id: "a" is the id of keys[0] too; each id must be unique`,
		`{"keys": [{"id": "a"}], "dials": [{"id": "a"}]}`: `config.dials[0].id: "a" is the id of keys[0] too`,
		`{"keys": [{"id": "a b"}]}`:                       `config.keys[0].id: must be letters, digits, _, . or -, such as "mic"`,
		`{"keys": [{"id": 3}]}`:                           `config.keys[0].id: must be a string`,
	} {
		_, err := parseText(text)
		if got := errText(err); !strings.HasPrefix(got, want) {
			t.Errorf("%s:\n got  %q\n want %q...", text, got, want)
		}
	}
}

// A status is a command, a source by name, or {"cmd": command}.
func TestStatusForms(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"status": ["a", "b"]}, {"status": {"cmd": ["c"]}}, {"status": {"source": "media"}},
		{"status": {"source": "exec", "args": ["d"]}}]}`)
	want := []core.SourceRef{{Name: "exec", Args: []string{"a", "b"}}, {Name: "exec", Args: []string{"c"}}, {Name: "media"}, {Name: "exec", Args: []string{"d"}}}
	for i, w := range want {
		got := cfg.Keys[i].(*CommandKey).Status.SourceRef
		if got.Name != w.Name || !slices.Equal(got.Args, w.Args) {
			t.Errorf("key %d: %+v, want %+v", i, got, w)
		}
	}
	for text, want := range map[string]string{
		`{"keys": [{"status": {"source": "denon"}}]}`:                    `config.keys[0].status.source: unknown source "denon"`,
		`{"keys": [{"status": {"source": "media", "x": 1}}]}`:            `config.keys[0].status.x: unknown field`,
		`{"keys": [{"status": {"cmd": []}}]}`:                            `config.keys[0].status.cmd: must be a non-empty list of strings`,
		`{"keys": [{"status": "media"}]}`:                                `config.keys[0].status: moved; use {"source": "media"}`,
		`{"keys": [{"status": ["s"], "refresh": ["player"]}]}`:           `config.keys[0].refresh[0]: moved; use "media"`,
		`{"keys": [{"status": ["s"], "refresh": ["denon"]}]}`:            `config.keys[0].refresh[0]: must be "audio", "media"`,
		`{"keys": [{"kind": "command"}]}`:                                `config.keys[0].kind: moved; use a key with no "kind"`,
		`{"keys": [{"status": ["s"], "label": "{1}"}]}`:                  `config.keys[0].label: {1} moved; use a named field, such as {level}`,
		`{"keys": [{"status": ["s"], "states": {"a": {"sub": "{2}"}}}]}`: `config.keys[0].states.a.sub: {2} moved; use a named field`,
	} {
		_, err := parseText(text)
		if got := errText(err); !strings.HasPrefix(got, want) {
			t.Errorf("%s:\n got  %q\n want %q...", text, got, want)
		}
	}
}

// An action is a command, a named action, or a composition of them; the
// check resolves each name.
func TestActionForms(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"press": {"then": [["a"], {"wait": {"delay": "300ms"}},
		{"all": [{"action": "media.pause-playing"}, ["b", "c"]]},
		{"wait": {"source": "media", "state": "paused", "timeout": "2s"}}]}}]}`)
	p := cfg.Keys[0].(*CommandKey).Press
	if p.Name != core.Then || len(p.Steps) != 4 {
		t.Fatalf("press %+v", p)
	}
	s := p.Steps
	if s[0].Name != "exec" || !slices.Equal(s[0].Args, []string{"a"}) || s[1].Name != core.WaitFor || s[1].Wait.Delay != 300*time.Millisecond {
		t.Errorf("steps 0, 1: %+v %+v", s[0], s[1])
	}
	if s[2].Name != core.All || s[2].Steps[0].Name != "media.pause-playing" || !slices.Equal(s[2].Steps[1].Args, []string{"b", "c"}) {
		t.Errorf("step 2: %+v", s[2])
	}
	if w := s[3].Wait; w.Source.Name != "media" || w.State != "paused" || w.Timeout != 2*time.Second {
		t.Errorf("step 3: %+v", w)
	}
	cfg = mustParse(t, `{"keys": [{"press": {"wait": {"source": {"cmd": ["st"]}, "state": "on", "every": "2s"}}}]}`)
	if w := cfg.Keys[0].(*CommandKey).Press.Wait; w.Every != 2*time.Second || w.Timeout != 0 || w.Source.Args[0] != "st" {
		t.Errorf("every: %+v", w)
	}
	for text, want := range map[string]string{
		`{"keys": [{"press": {"action": "denon.input"}}]}`:                                   `config.keys[0].press.action: unknown action "denon.input"`,
		`{"keys": [{"press": {"all": []}}]}`:                                                 `config.keys[0].press.all: must be a non-empty list of actions`,
		`{"keys": [{"press": {"then": [["a"], 3]}}]}`:                                        `config.keys[0].press.then[1]: must be a command`,
		`{"keys": [{"press": {"wait": {"delay": "soon"}}}]}`:                                 `config.keys[0].press.wait.delay: must be a time such as "2s" or "500ms"`,
		`{"keys": [{"press": {"wait": {"delay": "-1s"}}}]}`:                                  `config.keys[0].press.wait.delay: must be a time such as "2s" or "500ms"`,
		`{"keys": [{"press": {"wait": {"source": "media"}}}]}`:                               `config.keys[0].press.wait.state: must be a string`,
		`{"keys": [{"press": {"wait": {"source": "media", "state": "on", "every": "0s"}}}]}`: `config.keys[0].press.wait.every: must be a time such as "2s" or "500ms"`,
		`{"keys": [{"press": {"wait": {"source": "exec", "state": "on"}}}]}`:                 `config.keys[0].press.wait.source: the source "exec" needs "args"`,
		`{"keys": [{"status": {"source": "exec"}}]}`:                                         `config.keys[0].status: the source "exec" needs "args"`,
		`{"keys": [{"status": {"source": "follow"}}]}`:                                       `config.keys[0].status: the source "follow" needs "args"`,
		`{"keys": [{"press": {"x": 1}}]}`:                                                    `config.keys[0].press: must be a command (a list of strings), {"action": name`,
	} {
		_, err := parseText(text)
		if got := errText(err); !strings.HasPrefix(got, want) {
			t.Errorf("%s:\n got  %q\n want %q...", text, got, want)
		}
	}
}

// Names gives each source, action and topic that the config uses: the
// registry mounts only the modules that own one of them.
func TestNames(t *testing.T) {
	cfg := mustParse(t, `{"keys": [{"status": {"source": "media"}, "press": {"all": [{"action": "media.resume"}, ["x"]]}, "refresh": ["audio"]}],
		"dials": [{"status": ["s"], "refresh": [{"follow": ["f"]}]}], "media": {"hosts": {}}}`)
	got := cfg.Names()
	for _, n := range []string{"media", "media.resume", "exec", "audio", "follow"} {
		if !got[n] {
			t.Errorf("names %v: no %q", got, n)
		}
	}
	if got := testMods().Used(got); len(got) != 3 {
		t.Errorf("used %d modules", len(got))
	}
}
