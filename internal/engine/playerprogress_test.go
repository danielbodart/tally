package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// workConfig has a source whose press waits for the display, and a key that
// is no source.
var workConfig = strings.NewReplacer(
	`"press": ["watch", "tv"],`, `"press": {"all": [{"task": "Screen on", "do": [["screen"]]},
		{"task": "TV on", "do": [["watch", "tv"], {"wait": {"source": "display", "state": "tv", "timeout": "9s"}}]}]},`,
	`"when": {"source": "display", "state": "tv"}`, `"when": {"source": {"source": "key", "args": ["TV"]}, "state": "tv"}`,
	`{"id": "PC", "press": ["watch", "pc"]}`, `{"id": "PC", "press": {"then": [["watch", "pc"], {"wait": {"delay": "3s"}}]}}`,
).Replace(playerConfig)

// steps gives the names and the marks of the page "Progress", or "" for no
// page.
func (p *playerRig) steps() string {
	var out []string
	for _, pg := range p.book().Pages {
		if pg.Name == progressPage {
			for _, i := range pg.Items {
				out = append(out, i.Step.Name+" "+map[view.StepStatus]string{view.StepPending: "waits", view.StepRunning: "runs", view.StepSent: "sent",
					view.StepChecking: "checks", view.StepDone: "done", view.StepUnchecked: "unchecked", view.StepFailed: "failed"}[i.Step.Status])
			}
		}
	}
	return strings.Join(out, ", ")
}

// open gives the title of the page that a new turn opens.
func (p *playerRig) open() string { return p.book().Pages[p.book().Open].Title }

func TestProgressOpensAndGoesBack(t *testing.T) {
	p := newPlayerRig(t, workConfig)
	p.touch(0, 0, false)
	if b := p.book(); p.steps() != "Screen on done, TV on checks" || p.open() != "Progress" || b.Turn != 1 || b.Pages[1].Items[0].Step.Title != "TV" {
		t.Fatalf("a press of a source: %q, %+v", p.steps(), b)
	}
	p.at("tv")
	if p.steps() != "Screen on done, TV on done" || p.open() != "Progress" {
		t.Errorf("at the end: %q, open %q", p.steps(), p.open())
	}
	p.advance(doneFor - time.Millisecond)
	if p.steps() == "" {
		t.Error("the page goes too early")
	}
	p.advance(time.Millisecond)
	// The page goes with no new turn: a player on another page stays there.
	if b := p.book(); p.steps() != "" || p.open() != "Sources" || b.Turn != 1 || !slices.Equal(p.titles(), []string{"Sources", "The TV"}) {
		t.Errorf("after the end: %+v", b)
	}
}

func TestProgressAfterAFailure(t *testing.T) {
	for name, close := range map[string]func(p *playerRig){
		"a tap":              func(p *playerRig) { p.touch(1, 0, false) },
		"a hard key":         func(p *playerRig) { p.key("info", module.KeyPress) },
		"a key of the deck":  func(p *playerRig) { p.e.Feed(input.Event{Kind: input.KeyDown, Index: 3}); p.settle() },
		"the time of a mark": func(p *playerRig) { p.advance(p.e.failFor()) },
	} {
		p := newPlayerRig(t, workConfig)
		p.touch(0, 0, false)
		p.advance(9 * time.Second)
		p.advance(time.Minute)
		if p.steps() != "Screen on done, TV on failed" || p.open() != "Progress" {
			t.Errorf("%s: before it: %q, open %q", name, p.steps(), p.open())
		}
		if s := p.s.panel(0); s.Kind != view.PanelStrip || s.Strip.Reason == "" {
			t.Errorf("%s: the deck shows no failure: %+v", name, s)
		}
		close(p)
		if p.steps() != "" || p.open() != "Sources" || p.book().Turn != 1 {
			t.Errorf("%s: after it: %q, open %q", name, p.steps(), p.open())
		}
	}
}

// Only a press of a source on the player opens the page, and only with the
// option for it.
func TestProgressWithNoOpening(t *testing.T) {
	check := func(what string, p *playerRig) {
		t.Helper()
		if p.steps() == "" || p.open() != "Sources" || p.book().Turn != 0 {
			t.Errorf("%s: steps %q, open %q, turn %d", what, p.steps(), p.open(), p.book().Turn)
		}
	}
	p := newPlayerRig(t, workConfig)
	pressKey(p.rig, 0)
	check("a press on the deck", p)
	p = newPlayerRig(t, workConfig)
	p.touch(0, 1, false)
	check("a key that is no source", p)
	p = newPlayerRig(t, strings.Replace(workConfig, `"kind": "harmony",`, `"kind": "harmony", "progress": "page",`, 1))
	p.touch(0, 0, false)
	check("the option", p)
}

// When not all rows fit, the work that runs is on the first screen.
func TestProgressShowsTheWorkThatRuns(t *testing.T) {
	quick := strings.Repeat(`["x"], `, 6)
	p := newPlayerRig(t, strings.Replace(workConfig, `{"all": [{"task": "Screen on"`, `{"then": [`+quick+`{"task": "Screen on"`, 1))
	p.touch(0, 0, false)
	if s := p.steps(); !strings.HasPrefix(s, "TV on checks, ") || strings.Count(s, "done") != 7 {
		t.Errorf("rows %q", s)
	}
}

// An app has the screen: the page of the work comes back after it.
func TestProgressAndAnApp(t *testing.T) {
	p := newPlayerRig(t, workConfig)
	p.at("pc")
	p.touch(0, 1, false)
	if !slices.Equal(p.titles(), []string{"Sources", "Progress", "PC"}) || p.book().Pages[1].Items[0].ID != 0 {
		t.Fatalf("pages %q", p.titles())
	}
	p.touch(2, 0, false)
	if !slices.Equal(p.titles(), []string{"Pad"}) {
		t.Fatalf("pages %q", p.titles())
	}
	p.key("exit", module.KeyPress)
	if !slices.Equal(p.titles(), []string{"Sources", "Progress", "PC"}) || p.open() != "PC" {
		t.Errorf("after the app: %q, open %q", p.titles(), p.open())
	}
	p.advance(3 * time.Second)
	p.advance(doneFor)
	if !slices.Equal(p.titles(), []string{"Sources", "PC"}) || p.open() != "PC" {
		t.Errorf("after the press: %q, open %q", p.titles(), p.open())
	}
}
