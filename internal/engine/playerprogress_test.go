package engine

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/theme"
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
				out = append(out, i.Step.Name+" "+map[view.StepStatus]string{view.StepPending: "waits", view.StepRunning: "runs",
					view.StepDone: "done", view.StepUnchecked: "unchecked", view.StepFailed: "failed"}[i.Step.Status])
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
	if b := p.book(); p.steps() != "TV on runs, Screen on done" || p.open() != "Progress" || b.Turn != 1 || b.Pages[1].Items[0].Step.Title != "TV" {
		t.Fatalf("a press of a source: %q, %+v", p.steps(), b)
	}
	p.at("tv")
	if p.steps() != "TV on done, Screen on done" || p.open() != "Progress" {
		t.Errorf("at the end: %q, open %q", p.steps(), p.open())
	}
	p.advance(p.e.holdFor() - time.Millisecond)
	if p.steps() == "" {
		t.Error("the page goes too early")
	}
	p.advance(time.Millisecond)
	// The page goes with no new turn: a player on another page stays there.
	if b := p.book(); p.steps() != "" || p.open() != "Sources" || b.Turn != 1 || !slices.Equal(p.titles(), []string{"Sources", "The TV"}) {
		t.Errorf("after the end: %+v", b)
	}
}

// A failure shows on both surfaces until a new press with steps starts, or its
// source becomes live after all. Time and other inputs do not end it.
func TestAFailureStays(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(p *playerRig)
		left string // the steps after it, or "" for none
		open string
	}{
		{"a long time", func(p *playerRig) { p.advance(24 * time.Hour) }, "TV on failed, Screen on done", "Progress"},
		{"the volume", func(p *playerRig) { p.key("volumeUp", module.KeyPress) }, "TV on failed, Screen on done", "Progress"},
		{"a tap on the page", func(p *playerRig) { p.touch(1, 0, false) }, "TV on failed, Screen on done", "Progress"},
		{"a hard key", func(p *playerRig) { p.key("info", module.KeyPress) }, "TV on failed, Screen on done", "Progress"},
		{"a key of the deck", func(p *playerRig) { pressKey(p.rig, 3) }, "TV on failed, Screen on done", "Progress"},
		{"a new press on the player", func(p *playerRig) { p.touch(0, 1, false) }, "wait 3s runs, watch pc done", "Progress"},
		{"a new press on the deck", func(p *playerRig) { pressKey(p.rig, 1) }, "wait 3s runs, watch pc done", "Progress"},
		{"the source is live", func(p *playerRig) { p.at("tv") }, "", "Sources"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPlayerRig(t, workConfig)
			p.touch(0, 0, false)
			p.advance(9 * time.Second)
			if p.steps() != "TV on failed, Screen on done" || p.open() != "Progress" || p.book().Stay {
				t.Fatalf("before it: %q, open %q", p.steps(), p.open())
			}
			c.do(p)
			p.advance(p.e.holdFor())
			if p.steps() != c.left || p.open() != c.open {
				t.Errorf("the player: %q, open %q", p.steps(), p.open())
			}
			if s := p.s.panel(0); (s.Kind == view.PanelStrip) != (c.left != "") {
				t.Errorf("the deck: %+v", s)
			}
		})
	}
}

// Only a press on the player opens the page, and only with the option for it.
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
	p = newPlayerRig(t, strings.Replace(workConfig, `"kind": "harmony",`, `"kind": "harmony", "progress": "page",`, 1))
	p.touch(0, 0, false)
	check("the option", p)
}

// Each press on the player that puts steps in the work queue opens the page and
// keeps the display on: by a key, a hard key, a hold or a block.
func TestEachPressOpensTheProgress(t *testing.T) {
	const long = `{"then": [["x"], {"wait": {"delay": "3s"}}]}`
	cfg := strings.NewReplacer(`"longPress": ["off"]`, `"longPress": `+long, `"info": {"press": ["info"]}`, `"info": {"press": `+long+`}`,
		`{"label": "Broken", "press": ["bad"]}`, `{"label": "Block", "press": `+long+`}`, `"home": ["TV", "PC", "Bad"]`, `"home": ["TV", "PC", "Bad", "All-off"]`).Replace(workConfig)
	for name, press := range map[string]func(p *playerRig){
		"a key that is no source": func(p *playerRig) { p.touch(0, 1, false) },
		"a hold":                  func(p *playerRig) { p.touch(0, 3, true) },
		"Power, which is All off": func(p *playerRig) { p.key("power", module.KeyPress) },
		"a hard key":              func(p *playerRig) { p.key("info", module.KeyPress) },
		"a block":                 func(p *playerRig) { p.touch(1, 1, false) },
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlayerRig(t, cfg)
			p.at("tv")
			back := "Sources"
			if name == "a block" {
				back = "The TV"
			}
			turn := p.book().Turn
			press(p)
			if b := p.book(); p.open() != "Progress" || b.Turn != turn+1 || !b.Stay {
				t.Fatalf("open %q, turn %d, stay %t", p.open(), b.Turn-turn, b.Stay)
			}
			p.advance(3 * time.Second)
			if b := p.book(); p.open() != "Progress" || b.Stay {
				t.Errorf("at the end: open %q, stay %t", p.open(), b.Stay)
			}
			p.key("volumeUp", module.KeyPress)
			if p.steps() == "" || p.s.panel(0).Kind != view.PanelStrip {
				t.Error("the volume took the steps away")
			}
			p.advance(p.e.holdFor())
			if b := p.book(); p.steps() != "" || p.open() != back || b.Turn != turn+1 {
				t.Errorf("after the end: open %q, turn %d", p.open(), b.Turn-turn)
			}
		})
	}
}

// With no progress, both surfaces show the steps of a press that failed.
func TestAFailureShowsWithNoProgress(t *testing.T) {
	p := newPlayerRig(t, strings.Replace(workConfig, `"progress": true`, `"progress": false`, 1))
	p.touch(0, 0, false)
	if p.steps() != "" || p.book().Stay {
		t.Errorf("while it runs: %q", p.steps())
	}
	p.advance(9 * time.Second)
	if s := p.s.panel(0); p.steps() != "TV on failed, Screen on done" || p.open() != "Progress" || s.Kind != view.PanelStrip || s.Strip.Count != 2 {
		t.Errorf("after the failure: %q, %+v", p.steps(), s)
	}
}

// When not all rows fit, the work that runs is on the first screen.
func TestProgressShowsTheWorkThatRuns(t *testing.T) {
	quick := strings.Repeat(`["x"], `, 6)
	p := newPlayerRig(t, strings.Replace(workConfig, `{"all": [{"task": "Screen on"`, `{"then": [`+quick+`{"task": "Screen on"`, 1))
	p.touch(0, 0, false)
	if s := p.steps(); s != "TV on runs, Screen on done"+strings.Repeat(", x done", 6) {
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
	p.advance(p.e.holdFor())
	if !slices.Equal(p.titles(), []string{"Sources", "PC"}) || p.open() != "PC" {
		t.Errorf("after the press: %q, open %q", p.titles(), p.open())
	}
}

// A key with a state that means work, and with no entry for it, shows the same
// face with the ring on the deck and on the player. Each item has its own ring.
func TestTheSurfacesShowTheSameRunningKey(t *testing.T) {
	p := newPlayerRig(t, workConfig)
	p.at("warming")
	deck, i := p.face(0), p.book().Pages[0].Items[0]
	if deck.Sub != view.RunningWord || deck.Tone != theme.RunningTone || !near(deck.Hold, minRing) || deck.RingTone != theme.RunningTone {
		t.Errorf("the deck shows %+v", deck)
	}
	if i.Face.Sub != deck.Sub || i.Face.Tone != deck.Tone || !i.Running || i.Face.Hold != 0 {
		t.Errorf("the player shows %+v", i)
	}
	rings := map[byte]bool{0: true, workRing: true}
	for _, pg := range p.book().Pages {
		for _, i := range pg.Items {
			if i.Ring != 0 && rings[i.Ring] {
				t.Errorf("two items have the ring %d", i.Ring)
			}
			rings[i.Ring] = true
		}
	}
}

// The deck and the player show the same steps at each change of a press: the
// same names, states and order, and a step goes from both at the same time.
func TestTheSurfacesShowTheSameSteps(t *testing.T) {
	long := strings.Replace(workConfig, `{"all": [{"task": "Screen on"`, `{"then": [`+strings.Repeat(`["x"], `, 6)+`{"task": "Screen on"`, 1)
	failing := func(p *playerRig) { p.advance(9 * time.Second) }
	good := func(p *playerRig) { p.at("tv") }
	for _, c := range []struct {
		name, cfg string
		end       func(*playerRig)
		want      []string // the first step in the last changes. A failure stays
	}{
		{"a good end", workConfig, good, []string{"TV on 1", "TV on 2", ""}},
		{"a failure", workConfig, failing, []string{"TV on 1", "TV on 3"}},
		{"more steps than fit", long, good, []string{"TV on 1", "TV on 2", ""}},
	} {
		for _, from := range []string{"the deck", "the player"} {
			t.Run(c.name+", from "+from, func(t *testing.T) {
				p := newPlayerRig(t, c.cfg)
				var changes []string
				p.e.post(func() {
					p.e.work.viewers = append(p.e.work.viewers, func() {
						var deck, player []string
						text := func(s view.StripStep) string {
							return strings.TrimSpace(s.Name + " " + strconv.Itoa(int(s.Status)) + " " + s.Detail + s.Hint)
						}
						if s := p.s.panel(0); s.Kind == view.PanelStrip {
							for _, st := range s.Strip.Steps[:s.Strip.Count] {
								deck = append(deck, text(st))
							}
						}
						top := 0
						for _, pg := range p.e.players[0].book().Pages {
							for n, i := range pg.Items {
								if i.Step == nil {
									continue
								}
								if i.Y != n*rowSize {
									t.Errorf("row %d is at %d px", n, i.Y)
								}
								player, top = append(player, text(i.Step.StripStep)), pg.Top/rowSize
							}
						}
						// The page has all the steps, and shows the ones of the deck.
						if inView := player[top:min(len(player), top+workPlaces)]; !slices.Equal(deck, inView) {
							t.Errorf("change %d: the deck shows %q, the player %q of %q", len(changes), deck, inView, player)
						}
						if s := strings.Join(deck, ", "); len(changes) == 0 || changes[len(changes)-1] != s {
							changes = append(changes, s)
						}
					})
				})
				if from == "the deck" {
					pressKey(p.rig, 0)
				} else {
					p.touch(0, 0, false)
				}
				p.advance(p.e.holdFor())
				c.end(p)
				p.advance(p.e.holdFor())
				p.advance(time.Hour)
				var got []string
				for _, s := range changes[max(0, len(changes)-len(c.want)):] {
					first, _, _ := strings.Cut(s, ",")
					got = append(got, first[:min(len(first), len("TV on 1"))])
				}
				if !slices.Equal(got, c.want) {
					t.Errorf("the last changes %q, want %q; all: %q", got, c.want, changes)
				}
			})
		}
	}
}
