package cli

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/platform"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/streamdeck"
	"github.com/danielbodart/tally/internal/surface"
	"github.com/danielbodart/tally/internal/view"
)

var example = filepath.Join("..", "..", "examples", "dan-desktop.json")

// lines is a writer that sends each line it gets on a channel, so a test
// can wait for a line without a sleep.
type lines struct {
	mu  sync.Mutex
	all []string
	c   chan string
}

func newLines() *lines { return &lines{c: make(chan string, 256)} }

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range strings.Split(strings.TrimSuffix(string(p), "\n"), "\n") {
		l.all = append(l.all, s)
		l.c <- s
	}
	return len(p), nil
}

func (l *lines) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.all) == 0 {
		return ""
	}
	return strings.Join(l.all, "\n") + "\n"
}

// wait reads lines until one equals want.
func (l *lines) wait(t *testing.T, want string) {
	t.Helper()
	for {
		select {
		case s := <-l.c:
			if s == want {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no line %q in:\n%s", want, l.text())
		}
	}
}

type fixture struct {
	env            *env
	stdout, stderr *lines
	sigs           chan os.Signal
	decks          *opener
	runner         *runner
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{stdout: newLines(), stderr: newLines(), sigs: make(chan os.Signal, 2), decks: &opener{}, runner: &runner{}}
	f.env = newEnv("1.2.3", f.stdout, f.stderr)
	f.env.platform = func(log func(string)) platform.Set {
		return platform.Set{Runner: f.runner, Decks: f.decks}
	}
	f.env.signals = func() (<-chan os.Signal, func()) { return f.sigs, func() {} }
	f.env.clock = clock.NewFake(time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	f.env.artDir = func() string { return dir }
	f.env.stateFile = func() string { return filepath.Join(dir, "state", "tally", "theme.json") }
	return f
}

func (f *fixture) run(args ...string) int { return f.env.main(args) }

// runner is a fake Runner: every command succeeds with no output.
type runner struct {
	mu   sync.Mutex
	runs []string
}

func (r *runner) Run(argv []string) provider.Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs = append(r.runs, provider.Show(argv))
	return provider.Result{}
}

func TestCommandLine(t *testing.T) {
	usage := Usage + "\n"
	cases := []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"version", []string{"render", "--version"}, 0, "1.2.3\n", ""},
		{"version first", []string{"--version", "--help"}, 0, "1.2.3\n", ""},
		{"help", []string{"check", "--help"}, 0, usage, ""},
		{"h", []string{"-h"}, 0, usage, ""},
		{"no config", nil, 2, "", "tally: --config is required\n" + usage},
		{"unknown needs config first", []string{"foo"}, 2, "", "tally: --config is required\n" + usage},
		{"unknown", []string{"foo", "--config", example}, 2, "", "tally: 'foo' is not a command\n" + usage},
		{"config value", []string{"check", "--config"}, 2, "", "tally: --config needs a value\n" + usage},
		{"config flag value", []string{"check", "--config", "--out"}, 2, "", "tally: --config needs a value\n" + usage},
		{"check", []string{"check", "--config", example}, 0, example + ": ok\n", ""},
		{"missing", []string{"check", "--config", "/nonexistent/x.json"}, 1, "",
			"tally: /nonexistent/x.json: cannot read: no such file or directory\n"},
		{"render out", []string{"render", "--config", example}, 2, "", "tally: render needs --out DIR\n" + usage},
		{"render out value", []string{"render", "--config", example, "--out"}, 2, "", "tally: --out needs a value\n" + usage},
		{"calibrate inset", []string{"calibrate", "--inset", "abc", "--out", "x"}, 1, "", "tally: calibrate.inset: must be a number\n"},
		{"calibrate fraction", []string{"calibrate", "--inset", "3.5"}, 1, "", "tally: calibrate.inset: must be a whole number of pixels\n"},
		{"calibrate out of key", []string{"calibrate", "--inset", "2", "--offset-x", "3"}, 1, "",
			"tally: calibrate.offset.x: 3 moves the face out of the key: with an inset of 2, the offset must be from -2 to 2\n"},
		{"calibrate value", []string{"calibrate", "--offset-y"}, 2, "", "tally: --offset-y needs a value\n" + usage},
		{"calibrate y before out", []string{"calibrate", "--out", "--offset-y"}, 2, "", "tally: --offset-y needs a value\n" + usage},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			if code := f.run(c.args...); code != c.code {
				t.Errorf("code %d, want %d", code, c.code)
			}
			if got := f.stdout.text(); got != c.stdout {
				t.Errorf("stdout:\n%q\nwant:\n%q", got, c.stdout)
			}
			if got := f.stderr.text(); got != c.stderr {
				t.Errorf("stderr:\n%q\nwant:\n%q", got, c.stderr)
			}
		})
	}
}

func TestCheckError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte(`{"brightness": 200}`), 0o666); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	if code := f.run("check", "--config", path); code != 1 {
		t.Errorf("code %d", code)
	}
	if got, want := f.stderr.text(), "tally: config.brightness: must be from 0 to 100\n"; got != want {
		t.Errorf("stderr %q, want %q", got, want)
	}
}

// TestCalibrateVectors checks keyAreaJson, turnArea and slug against the TS.
func TestCalibrateVectors(t *testing.T) {
	var b struct {
		Slug        []struct{ Name, Slug string }
		KeyAreaJSON []struct {
			Area view.KeyArea
			JSON string
		} `json:"keyAreaJson"`
		TurnArea []struct {
			Area, Result view.KeyArea
			Dial, Ticks  int
			Same         bool
		}
	}
	if err := json.Unmarshal(golden.Read(t, "vectors/behaviour.json"), &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Slug) == 0 || len(b.KeyAreaJSON) == 0 || len(b.TurnArea) == 0 {
		t.Fatal("no vectors")
	}
	for _, c := range b.Slug {
		if got := slug(c.Name); got != c.Slug {
			t.Errorf("slug(%q) = %q, want %q", c.Name, got, c.Slug)
		}
	}
	if got := slug("İx"); got != "i-x" {
		t.Errorf("slug of U+0130: %q", got)
	}
	for _, c := range b.KeyAreaJSON {
		if got := keyAreaJSON(c.Area); got != c.JSON {
			t.Errorf("keyAreaJson(%v) = %s, want %s", c.Area, got, c.JSON)
		}
	}
	for _, c := range b.TurnArea {
		got, changed := turnArea(c.Area, c.Dial, c.Ticks)
		if got != c.Result || changed == c.Same {
			t.Errorf("turnArea(%v, %d, %d) = %v %v, want %v same %v", c.Area, c.Dial, c.Ticks, got, changed, c.Result, c.Same)
		}
	}
}

func TestCalibrateFile(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(t.TempDir(), "new")
	if code := f.run("calibrate", "--config", example, "--offset-y", "0", "--out", dir); code != 0 {
		t.Fatalf("code %d: %s", code, f.stderr.text())
	}
	want := `{"keyArea":{"inset":3,"offset":{"x":-3,"y":0}}}` + "\nwrote " + dir + "/calibrate.png\n"
	if got := f.stdout.text(); got != want {
		t.Errorf("stdout %q, want %q", got, want)
	}
	d := golden.ComparePixels(golden.PNG(t, golden.PNGPath("calibration/key-test", "4")), readPNG(t, dir+"/calibrate.png"))
	t.Logf("calibrate.png: %s", d)
	if !passes(t, "calibrate.png", d) {
		t.Error("calibrate.png does not match the TS")
	}
}

func readPNG(t *testing.T, path string) *image.NRGBA {
	t.Helper()
	n, err := golden.ReadPNG(path)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// passes is the pixel rule of the render tests. A case that misses the
// strict rule of docs/architecture.md is logged. It fails only when it is worse than
// the known residual of the stroked icons (golden.Diff.Residual).
func passes(t *testing.T, name string, d golden.Diff) bool {
	t.Helper()
	if d.Pass() {
		return true
	}
	t.Logf("%s misses the strict rule: %s", name, d)
	return d.Residual()
}

// TestRenderParity is G5 in Go: the files of `tally render` for both
// configs, with and without --faces, are the files the TS wrote, and
// each SVG and its pixels at scale 2 match the golden case of the same
// name.
// withOriginalTheme gives a copy of the config at path with the theme of
// examples/original-theme.json, which is theme.Original().
func withOriginalTheme(t *testing.T, path string) string {
	t.Helper()
	var example struct {
		Theme json.RawMessage `json:"theme"`
	}
	if err := json.Unmarshal(readFile(t, originalTheme), &example); err != nil {
		t.Fatal(err)
	}
	text := strings.TrimRight(string(readFile(t, path)), "\n")
	body, ok := strings.CutSuffix(text, "}")
	if !ok {
		t.Fatalf("%s: does not end with }", path)
	}
	out := filepath.Join(t.TempDir(), filepath.Base(path))
	if err := os.WriteFile(out, []byte(body+`, "theme": `+string(example.Theme)+"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRenderParity(t *testing.T) {
	var lists map[string][]string
	if err := json.Unmarshal(golden.Read(t, "render-files.json"), &lists); err != nil {
		t.Fatal(err)
	}
	cases := map[string]golden.Case{}
	for _, c := range golden.Cases(t) {
		cases[c.Name] = c
	}
	// The golden files were drawn with the layout of the TypeScript
	// tally, so both configs get the theme of theme.Original().
	configs := map[string]string{"dan-desktop": originalTheme, "dan-live": withOriginalTheme(t, golden.Path("configs/dan-live.json"))}
	r, _, err := drawing()
	if err != nil {
		t.Fatal(err)
	}
	var checked atomic.Int32
	t.Run("runs", func(t *testing.T) {
		for run, want := range lists {
			name, faces := strings.CutSuffix(run, " --faces")
			t.Run(run, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t)
				out := t.TempDir()
				cfg := configs[name]
				if code := f.run(append([]string{"render", "--config", cfg, "--out", out}, flagIf(faces, "--faces")...)...); code != 0 {
					t.Fatalf("code %d: %s", code, f.stderr.text())
				}
				if got := f.stdout.text(); got != "wrote "+itoa(len(want))+" files to "+out+"\n" {
					t.Errorf("stdout %q", got)
				}
				if !faces {
					return
				}
				// The SVG of each file, in order, with no pixels.
				c, err := loadConfig(cfg)
				if err != nil {
					t.Fatal(err)
				}
				var got, compare []string
				_, err = renderAll(c, t.TempDir(), r, noPixels{}, renderOptions{faces: true, onSVG: func(file, svg string, scale float64) {
					got = append(got, file+".png")
					gc, ok := cases["render/"+name+"/"+file]
					if !ok {
						return
					}
					if want := golden.SVG(t, gc.Name); svg != want {
						t.Errorf("%s: SVG differs\n got: %s\nwant: %s", gc.Name, svg, want)
						return
					}
					compare = append(compare, file)
				}})
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(got, want) {
					t.Errorf("files:\n%v\nwant:\n%v", got, want)
				}
				// The pixels of the files that the command wrote.
				var wg sync.WaitGroup
				sem := make(chan struct{}, 8)
				for _, file := range compare {
					wg.Go(func() {
						sem <- struct{}{}
						defer func() { <-sem }()
						gc := "render/" + name + "/" + file
						d := golden.ComparePixels(golden.PNG(t, golden.PNGPath(gc, "2")), readPNG(t, filepath.Join(out, file+".png")))
						if !passes(t, gc, d) {
							t.Errorf("%s: pixels do not match: %s", gc, d)
						}
						checked.Add(1)
					})
				}
				wg.Wait()
			})
		}
	})
	if checked.Load() == 0 {
		t.Error("no golden case was checked")
	}
}

// noPixels is a Rasterizer that gives a 1 x 1 image, for tests of the SVG.
type noPixels struct{}

func (noPixels) Rasterize(string, float64) (*image.NRGBA, error) {
	return image.NewNRGBA(image.Rect(0, 0, 1, 1)), nil
}

func TestRenderFileList(t *testing.T) {
	var lists map[string][]string
	if err := json.Unmarshal(golden.Read(t, "render-files.json"), &lists); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	out := t.TempDir()
	if code := f.run("render", "--config", example, "--out", out); code != 0 {
		t.Fatal(f.stderr.text())
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := slices.Clone(lists["dan-desktop"])
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

// TestRenderLive runs the statuses once with the fake runner: each key
// and dial with a status gets a "now" file.
func TestRenderLive(t *testing.T) {
	f := newFixture(t)
	out := t.TempDir()
	if code := f.run("render", "--live", "--config", example, "--out", out); code != 0 {
		t.Fatal(f.stderr.text())
	}
	for _, name := range []string{"key-0-now.png", "key-5-now.png", "dial-0-now.png", "dial-3-now.png"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Error(err)
		}
	}
	if len(f.runner.runs) == 0 {
		t.Error("no status ran")
	}
}

func TestDaemonStopsAtSignal(t *testing.T) {
	f := newFixture(t)
	code := make(chan int)
	go func() { code <- f.run("--config", example) }()
	f.stderr.wait(t, "tally 1.2.3")
	f.stderr.wait(t, "no Stream Deck + yet; waiting")
	f.sigs <- syscall.SIGTERM
	if c := <-code; c != 0 {
		t.Errorf("code %d", c)
	}
	logs := f.stderr.text()
	if !strings.Contains(logs, "SIGTERM: clearing the deck\nstopped\n") {
		t.Errorf("log:\n%s", logs)
	}
}

func TestDaemonBadConfig(t *testing.T) {
	f := newFixture(t)
	if code := f.run("--config", "/nonexistent/x.json"); code != 1 {
		t.Errorf("code %d", code)
	}
	if got := f.stderr.text(); got != "tally: /nonexistent/x.json: cannot read: no such file or directory\n" {
		t.Errorf("stderr %q", got)
	}
}

func TestCalibrateOnDeck(t *testing.T) {
	f := newFixture(t)
	d := f.decks.plug()
	code := make(chan int)
	go func() { code <- f.run("calibrate", "--inset", "3", "--offset-x", "-3") }()
	f.stdout.wait(t, `{"keyArea":{"inset":3,"offset":{"x":-3,"y":0}}}`)
	f.stderr.wait(t, "calibrate: turn the first dial for offset x, the second for offset y, the third for the inset. Ctrl-C to end.")
	d.waitCall(t, "brightness 70")
	d.events <- streamdeck.Event{Kind: streamdeck.DialTurn, Index: 1, Ticks: 2}
	f.stdout.wait(t, `{"keyArea":{"inset":3,"offset":{"x":-3,"y":2}}}`)
	// Out of the key: refused, and nothing printed.
	d.events <- streamdeck.Event{Kind: streamdeck.DialTurn, Index: 0, Ticks: -1}
	d.events <- streamdeck.Event{Kind: streamdeck.KeyDown, Index: 0}
	d.events <- streamdeck.Event{Kind: streamdeck.DialTurn, Index: 2, Ticks: 1}
	f.stdout.wait(t, `{"keyArea":{"inset":4,"offset":{"x":-3,"y":2}}}`)
	f.sigs <- syscall.SIGINT
	if c := <-code; c != 0 {
		t.Errorf("code %d", c)
	}
	want := `{"keyArea":{"inset":3,"offset":{"x":-3,"y":0}}}
{"keyArea":{"inset":3,"offset":{"x":-3,"y":2}}}
{"keyArea":{"inset":4,"offset":{"x":-3,"y":2}}}
final: {"keyArea":{"inset":4,"offset":{"x":-3,"y":2}}}
`
	if got := f.stdout.text(); got != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", got, want)
	}
	d.waitCall(t, "clear")
	d.waitCall(t, "close")
}

// opener is a fake Opener with at most one deck.
type opener struct {
	mu   sync.Mutex
	deck *deck
}

func (o *opener) plug() *deck {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.deck = &deck{events: make(chan streamdeck.Event, 16), calls: make(chan string, 64)}
	return o.deck
}

func (o *opener) List() ([]streamdeck.Info, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.deck == nil {
		return nil, nil
	}
	return []streamdeck.Info{o.deck.Info()}, nil
}

func (o *opener) Open(string) (surface.Deck, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.deck, nil
}

// deck is a fake deck that drops its images.
type deck struct {
	events chan streamdeck.Event
	calls  chan string
	once   sync.Once
}

func (d *deck) Info() streamdeck.Info {
	return streamdeck.Info{Model: streamdeck.Plus(), Path: "/dev/hidraw9", Serial: "S"}
}
func (d *deck) Events() <-chan streamdeck.Event            { return d.events }
func (d *deck) Err() error                                 { return nil }
func (d *deck) SetKeyJPEG(int, []byte) error               { return nil }
func (d *deck) SetStripJPEG(image.Rectangle, []byte) error { return nil }
func (d *deck) SetBrightness(p int) error                  { d.calls <- "brightness " + itoa(p); return nil }
func (d *deck) Clear() error                               { d.calls <- "clear"; return nil }
func (d *deck) Close() error {
	d.once.Do(func() { d.calls <- "close" })
	return nil
}

func (d *deck) waitCall(t *testing.T, want string) {
	t.Helper()
	for {
		select {
		case c := <-d.calls:
			if c == want {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no call %q", want)
		}
	}
}

func flagIf(on bool, f string) []string {
	if on {
		return []string{f}
	}
	return nil
}

var (
	itoa       = strconv.Itoa
	loadConfig = config.Load
)
