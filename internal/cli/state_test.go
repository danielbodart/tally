package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/streamdeck"
)

func writeState(t *testing.T, f *fixture, text string) string {
	t.Helper()
	file := f.env.stateFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// The chord on the deck enters the mode; a turn and the chord again
// save the change to the state file, which `tally theme` prints.
func TestDaemonConfigModeSaves(t *testing.T) {
	f := newFixture(t)
	d := f.decks.plug()
	code := make(chan int)
	go func() { code <- f.run("--config", example) }()
	d.waitCall(t, "brightness 50") // the brightness of the example
	chord := func() {
		for _, e := range []streamdeck.Event{
			{Kind: streamdeck.DialDown, Index: 0}, {Kind: streamdeck.DialDown, Index: 3},
			{Kind: streamdeck.DialUp, Index: 0}, {Kind: streamdeck.DialUp, Index: 3},
		} {
			d.events <- e
		}
	}
	chord()
	f.stderr.wait(t, "configuration mode: on")
	// The mode starts at Theme, Preset: one tick picks Night ink. A press
	// of dial 1 goes to Keys, Zoom: 105 % makes the icon 56.5 px.
	d.events <- streamdeck.Event{Kind: streamdeck.DialTurn, Index: 2, Ticks: 1}
	d.events <- streamdeck.Event{Kind: streamdeck.DialDown, Index: 0}
	d.events <- streamdeck.Event{Kind: streamdeck.DialUp, Index: 0}
	d.events <- streamdeck.Event{Kind: streamdeck.DialTurn, Index: 2, Ticks: 1}
	chord()
	f.stderr.wait(t, "configuration mode: saved (chord)")
	data, err := os.ReadFile(f.env.stateFile())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"iconSize": 56.5`) || !strings.Contains(string(data), `"preset": "night"`) {
		t.Errorf("state file:\n%s", data)
	}
	f.sigs <- syscall.SIGTERM
	if c := <-code; c != 0 {
		t.Errorf("code %d", c)
	}
	// No dial command ran: the chord dials press on release only alone.
	for _, r := range f.runner.runs {
		if strings.Contains(r, "mute") || strings.Contains(r, "play-pause") {
			t.Errorf("ran %q", r)
		}
	}
	g := newFixture(t)
	g.env.stateFile = f.env.stateFile
	if code := g.run("theme", "--config", example); code != 0 {
		t.Fatal(g.stderr.text())
	}
	if out := g.stdout.text(); !strings.Contains(out, `"iconSize": 56.5`) || !strings.Contains(out, `"labelSize": 27.5`) || !strings.Contains(out, `"preset": "night"`) {
		t.Errorf("theme:\n%s", out)
	}
}

func TestDaemonLoadsOverrides(t *testing.T) {
	f := newFixture(t)
	file := writeState(t, f, `{"brightness": 40}`)
	d := f.decks.plug()
	code := make(chan int)
	go func() { code <- f.run("--config", example) }()
	f.stderr.wait(t, "overrides from "+file)
	d.waitCall(t, "brightness 40")
	f.sigs <- syscall.SIGTERM
	<-code
}

func TestDaemonIgnoresBadOverrides(t *testing.T) {
	f := newFixture(t)
	file := writeState(t, f, `{"theme": {"key": {"labelSize": 99}}}`)
	d := f.decks.plug()
	code := make(chan int)
	go func() { code <- f.run("--config", example) }()
	f.stderr.wait(t, "ignored the overrides in "+file+": overrides.theme.key.labelSize: must be from 8 to 40")
	d.waitCall(t, "brightness 50") // the brightness of the example
	f.sigs <- syscall.SIGTERM
	<-code
}

func TestThemeCommand(t *testing.T) {
	f := newFixture(t)
	if code := f.run("theme"); code != 0 || f.stdout.text() != "{}\n" {
		t.Errorf("no file: %d %q", code, f.stdout.text())
	}
	file := writeState(t, f, `{"theme": {"panel": {"padY": 12}}}`)
	g := newFixture(t)
	g.env.stateFile = f.env.stateFile
	// The short form comes out as the long forms that differ.
	if code := g.run("theme"); code != 0 {
		t.Fatal(g.stderr.text())
	}
	want := "{\n  \"theme\": {\n    \"panel\": {\n      \"padTop\": 12,\n      \"padBottom\": 12\n    }\n  }\n}\n"
	if got := g.stdout.text(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	h := newFixture(t)
	h.env.stateFile = f.env.stateFile
	if code := h.run("theme", "--reset"); code != 0 || h.stdout.text() != "removed "+file+"\n" {
		t.Errorf("reset: %d %q", code, h.stdout.text())
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}

// The saved colours come out in capitals, and a colour that is the
// default is no difference.
func TestThemeCommandColours(t *testing.T) {
	f := newFixture(t)
	writeState(t, f, `{"theme": {"colors": {"active": "#14c8b4", "level": "#2BD46A"}}}`)
	g := newFixture(t)
	g.env.stateFile = f.env.stateFile
	if code := g.run("theme"); code != 0 {
		t.Fatal(g.stderr.text())
	}
	want := "{\n  \"theme\": {\n    \"colors\": {\n      \"active\": \"#14C8B4\"\n    }\n  }\n}\n"
	if got := g.stdout.text(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSaveOverrides(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state", "tally", "theme.json")
	cfg, err := config.Parse([]byte(`{"version": 2}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	base := cfg.Look()
	l := base
	l.Theme.Key.Label = 18
	l.KeyArea.Inset = 2
	if err := saveOverrides(file, base, l); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := config.ParseOverrides(data, base)
	if err != nil || got != l {
		t.Errorf("read back %+v %v\n%s", got, err, data)
	}
	entries, _ := os.ReadDir(filepath.Dir(file))
	if len(entries) != 1 {
		t.Errorf("files %v: a temporary file stayed", entries)
	}
	// Back to the base: the file goes.
	if err := saveOverrides(file, base, base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}

func TestRenderConfigMode(t *testing.T) {
	f := newFixture(t)
	out := t.TempDir()
	if code := f.run("render", "--config", example, "--out", out, "--config-mode"); code != 0 {
		t.Fatal(f.stderr.text())
	}
	for _, s := range modeSteps {
		for _, name := range []string{"config-mode-" + s.name + "-deck.png", "config-mode-" + s.name + "-panel-2.png"} {
			if _, err := os.Stat(filepath.Join(out, name)); err != nil {
				t.Error(err)
			}
		}
	}
	if len(f.runner.runs) != 0 {
		t.Errorf("ran %q", f.runner.runs)
	}
}

// render --config-mode starts no follow command and runs no command: a
// follow command that would leave a file leaves none.
func TestRenderConfigModeStartsNoFollowProcess(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "followed")
	cfg := filepath.Join(dir, "follow.json")
	text := `{"version": 2, "keys": [{"label": "A", "status": ["/bin/sh", "-c", "touch ` + marker + `.status"],
		"refresh": [{"follow": ["/bin/sh", "-c", "touch ` + marker + `; sleep 5"]}, {"interval": 1}]}]}`
	if err := os.WriteFile(cfg, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := f.run("render", "--config", cfg, "--out", t.TempDir(), "--config-mode"); code != 0 {
		t.Fatal(f.stderr.text())
	}
	for _, p := range []string{marker, marker + ".status"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s: a command ran: %v", p, err)
		}
	}
}
