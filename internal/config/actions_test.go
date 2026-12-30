package config

import (
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/core"
)

// A task is a then with a label. An each gives an all of one copy for
// each item but the excepted one, with {item} and the fields of the item
// filled. The run fills the other vars, such as {value}.
func TestTaskAndEach(t *testing.T) {
	c := mustParse(t, `{"keys": [{"label": "A", "press": {"all": [
			{"task": "Sky on", "hint": "Point the remote at {name}", "do": [["ir", "power"],
				{"wait": {"source": {"cmd": ["sky"]}, "state": "on", "timeout": "2m", "reason": "did not turn on in 2 min"}}]},
			{"each": [{"item": "sky", "name": "Sky"}, {"item": "tv", "name": "TV"}, "pc"], "except": ["tv"],
				"do": {"task": "{name} standby", "do": [["standby", "{item}", "{value}"]]}}]}}]}`)
	press := *c.Keys[0].(*CommandKey).Press
	task := press.Steps[0]
	if task.Name != core.Then || task.Task != "Sky on" || task.Hint != "Point the remote at {name}" || len(task.Steps) != 2 {
		t.Errorf("task %+v", task)
	}
	if w := task.Steps[1].Wait; w.Reason != "did not turn on in 2 min" {
		t.Errorf("wait %+v", w)
	}
	each := press.Steps[1]
	if each.Name != core.All || len(each.Steps) != 2 {
		t.Fatalf("each %+v", each)
	}
	if s := each.Steps[0]; s.Task != "Sky standby" || strings.Join(s.Steps[0].Args, " ") != "standby sky {value}" {
		t.Errorf("first copy %+v", s)
	}
	if s := each.Steps[1]; s.Task != "{name} standby" || s.Steps[0].Args[1] != "pc" {
		t.Errorf("a string item %+v", s)
	}
}

func TestActionFormsRefuseBadOnes(t *testing.T) {
	key := func(press string) string { return `{"keys": [{"label": "A", "press": ` + press + `}]}` }
	cases := map[string]struct{ text, want string }{
		"task in task":       {key(`{"task": "A", "do": [{"task": "B", "do": [["x"]]}]}`), "a task cannot hold another task"},
		"task no label":      {key(`{"task": "", "do": [["x"]]}`), "must name the task"},
		"task no do":         {key(`{"task": "A", "do": []}`), "non-empty list"},
		"reason, no timeout": {key(`{"wait": {"source": {"cmd": ["x"]}, "state": "on", "reason": "no"}}`), `needs "timeout"`},
		"each no item":       {key(`{"each": [{"name": "A"}], "do": ["x"]}`), `needs "item"`},
		"each no do":         {key(`{"each": ["a"]}`), `needs "do"`},
		"each empty":         {key(`{"each": [], "do": ["x"]}`), "non-empty list of items"},
	}
	for name, tc := range cases {
		_, err := parseText(tc.text)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}
