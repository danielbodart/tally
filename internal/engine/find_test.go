package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// findConfig has the alert on key 0, as one action, and on key 1, as a task.
var findConfig = strings.NewReplacer(
	`"press": ["watch", "tv"],`, `"press": {"action": "surface.find", "args": ["sofa"]},`,
	`{"id": "PC", "press": ["watch", "pc"]}`, `{"id": "PC", "press": {"task": "Find it", "do": [{"action": "surface.find", "args": ["sofa"]}]}, "states": {"failed": {"sub": "NO"}}}`,
).Replace(playerConfig)

func TestFind(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(p *playerRig, key int)
		fail string
	}{
		{"a person has it", func(p *playerRig, _ int) { p.feed(PlayerFound{}) }, ""},
		{"the key again", func(p *playerRig, key int) { pressKey(p.rig, key); p.advance(sameMoment) }, ""},
		{"nobody", func(p *playerRig, _ int) { p.advance(findFor) }, "nobody found it"},
		{"the remote goes", func(p *playerRig, _ int) { p.feed(PlayerLost{}) }, NoLink},
		{"the remote starts again", func(p *playerRig, _ int) { p.feed(PlayerConnected{}) }, "the remote started again"},
	} {
		for key, kind := range []string{"an action", "a task"} {
			t.Run(c.name+", "+kind, func(t *testing.T) {
				p := newPlayerRig(t, findConfig)
				p.feed(PlayerConnected{})
				pressKey(p.rig, key)
				p.advance(time.Second)
				if k, _ := p.s.key(key); k.Face.Sub != view.RunningWord {
					t.Errorf("the key says %q", k.Face.Sub)
				}
				if !slices.Equal(p.out.finds, []bool{true}) {
					t.Fatalf("it runs: %v", p.out.finds)
				}
				c.end(p, key)
				p.advance(time.Second)
				if !slices.Equal(p.out.finds, []bool{true, false}) {
					t.Errorf("at the end: %v", p.out.finds)
				}
				if k, _ := p.s.key(key); k.Face.Sub == view.RunningWord {
					t.Error("the key still runs")
				}
				told := strings.Contains(strings.Join(p.logs.all(), "\n"), "exited 1: "+c.fail)
				if told != (c.fail != "") {
					t.Errorf("log %q", p.logs.all())
				}
				if strings.HasSuffix(p.steps(), " failed") != (c.fail != "") {
					t.Errorf("steps %q", p.steps())
				}
			})
		}
	}
}

// A remote with no link fails at once.
func TestFindARemoteThatSleeps(t *testing.T) {
	p := newPlayerRig(t, findConfig)
	pressKey(p.rig, 1)
	if p.steps() != "Find it failed" || p.out.finds != nil {
		t.Errorf("steps %q, %v", p.steps(), p.out.finds)
	}
}

// Another press with steps stops the alert, as each press that runs.
func TestAnotherPressEndsTheAlert(t *testing.T) {
	p := newPlayerRig(t, strings.Replace(findConfig, `"press": ["bad"], "states"`, `"press": {"then": [["x"], ["y"]]}, "states"`, 1))
	p.feed(PlayerConnected{})
	pressKey(p.rig, 1)
	pressKey(p.rig, 3)
	p.advance(sameMoment)
	if !slices.Equal(p.out.finds, []bool{true, false}) {
		t.Errorf("%v", p.out.finds)
	}
	pressKey(p.rig, 1)
	p.feed(module.Key{Code: 1, Kind: module.KeyRelease})
	if !slices.Equal(p.out.finds, []bool{true, false, true}) {
		t.Errorf("the key does not start it again: %v", p.out.finds)
	}
}
