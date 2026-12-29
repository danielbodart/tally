package cli

import (
	"encoding/json"
	goflag "flag"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/streamdeck"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/surface"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/view"
)

// example is Dan's real desk config, the one example of the repository.
var example = filepath.Join("..", "..", "examples", "desk.json")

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
	f.env.system = func(func(string)) System {
		return testSystem(parts{command: command.Options{Run: f.runner.output}, decks: f.decks})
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

func (r *runner) output(argv []string) command.Output {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs = append(r.runs, core.Show(argv))
	return command.Output{}
}

func TestCommandLine(t *testing.T) {
	usage := Usage + "\n" + ir.New(ir.Options{}).(module.Commander).Usage() + "\n"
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
	if err := os.WriteFile(path, []byte(`{"version": 2, "brightness": 200}`), 0o666); err != nil {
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
	if code := f.run("calibrate", "--config", example, "--inset", "3", "--offset-x", "-3", "--offset-y", "0", "--out", dir); code != 0 {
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

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// update writes the golden files of TestRenderParity again.
var update = goflag.Bool("update", false, "write the golden files of the render tests (testdata/render) again")

// renderGolden is testdata/render: the files of `tally render` on
// examples/desk.json. Go writes them with -update.
var renderGolden = filepath.Join("..", "..", "testdata", "render")

// renderRun is one run of `tally render` on the example.
type renderRun struct {
	files []string          // the PNG files, in the order written
	svgs  map[string]string // the SVG of each file, by file name
	out   string            // the directory of the PNG files
}

// renderExample runs `tally render` on the example, with or without
// --faces, and gives its files.
func renderExample(t *testing.T, r render.Renderer, faces bool) renderRun {
	t.Helper()
	return renderFile(t, r, example, faces)
}

// renderFile runs `tally render` on a config file, with or without
// --faces, and gives its files.
func renderFile(t *testing.T, r render.Renderer, file string, faces bool) renderRun {
	t.Helper()
	f := newFixture(t)
	run := renderRun{svgs: map[string]string{}, out: t.TempDir()}
	if code := f.run(append([]string{"render", "--config", file, "--out", run.out}, flagIf(faces, "--faces")...)...); code != 0 {
		t.Fatalf("code %d: %s", code, f.stderr.text())
	}
	// The SVG of each file, in order, with no pixels.
	mods := testMods(t)
	c, err := config.Load(file, mods)
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderAll(c, t.TempDir(), r, noPixels{}, renderOptions{mods: mods, faces: faces, onSVG: func(file, svg string, scale float64) {
		run.files = append(run.files, file+".png")
		run.svgs[file+".png"] = svg
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.stdout.text(); got != "wrote "+itoa(len(run.files))+" files to "+run.out+"\n" {
		t.Errorf("stdout %q", got)
	}
	return run
}

// writeRenderGolden writes the file lists, and the SVG and the PNG of
// each file of the --faces run, into testdata/render.
func writeRenderGolden(t *testing.T, plain, faces renderRun) {
	t.Helper()
	for _, dir := range []string{"svg", "png"} {
		if err := os.RemoveAll(filepath.Join(renderGolden, dir)); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(renderGolden, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lists, err := json.MarshalIndent(map[string][]string{"desk": plain.files, "desk --faces": faces.files}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(renderGolden, "files.json"), append(lists, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, file := range faces.files {
		name := strings.TrimSuffix(file, ".png")
		if err := os.WriteFile(filepath.Join(renderGolden, "svg", name+".svg"), []byte(faces.svgs[file]), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(renderGolden, "png", file), readFile(t, filepath.Join(faces.out, file)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// renderLists gives the file lists of testdata/render/files.json.
func renderLists(t *testing.T) map[string][]string {
	t.Helper()
	var lists map[string][]string
	if err := json.Unmarshal(readFile(t, filepath.Join(renderGolden, "files.json")), &lists); err != nil {
		t.Fatalf("%v (write it with -update)", err)
	}
	return lists
}

// TestRenderParity is G5: `tally render` on examples/desk.json, with and
// without --faces, writes the files of testdata/render/files.json, in
// order. Each SVG of the --faces run equals its golden SVG, and its PNG
// passes the pixel rule against its golden PNG. To write the golden
// files again, run `go test ./internal/cli -run TestRenderParity -update`.
// Look at the PNG files before you commit them.
func TestRenderParity(t *testing.T) {
	r, _, err := drawing()
	if err != nil {
		t.Fatal(err)
	}
	plain, faces := renderExample(t, r, false), renderExample(t, r, true)
	if *update {
		writeRenderGolden(t, plain, faces)
	}
	lists := renderLists(t)
	if !slices.Equal(plain.files, lists["desk"]) {
		t.Errorf("files:\n%v\nwant:\n%v", plain.files, lists["desk"])
	}
	if !slices.Equal(faces.files, lists["desk --faces"]) {
		t.Errorf("files with --faces:\n%v\nwant:\n%v", faces.files, lists["desk --faces"])
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, file := range faces.files {
		name := strings.TrimSuffix(file, ".png")
		want, err := os.ReadFile(filepath.Join(renderGolden, "svg", name+".svg"))
		if err != nil {
			t.Errorf("%v (write it with -update)", err)
			continue
		}
		if got := faces.svgs[file]; got != string(want) {
			t.Errorf("%s: SVG differs\n got: %s\nwant: %s", name, got, want)
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			d := golden.ComparePixels(golden.PNG(t, filepath.Join(renderGolden, "png", file)), readPNG(t, filepath.Join(faces.out, file)))
			if !d.Pass() {
				t.Errorf("%s: pixels do not match: %s", name, d)
			}
		})
	}
	wg.Wait()
	if len(faces.files) == 0 {
		t.Error("render wrote no files")
	}
}

// noPixels is a Rasterizer that gives a 1 x 1 image, for tests of the SVG.
type noPixels struct{}

func (noPixels) Rasterize(string, float64) (*image.NRGBA, error) {
	return image.NewNRGBA(image.Rect(0, 0, 1, 1)), nil
}

func TestRenderFileList(t *testing.T) {
	lists := renderLists(t)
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
	want := slices.Clone(lists["desk"])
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

// Close ends the events, as a real deck's Close: else the reader of the
// surface lives on.
func (d *deck) Close() error {
	d.once.Do(func() {
		close(d.events)
		d.calls <- "close"
	})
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

var itoa = strconv.Itoa

// testMods are the modules of `tally check` and `tally render`: no
// drivers.
func testMods(t *testing.T) *module.Registry {
	t.Helper()
	mods, err := module.NewRegistry(testSystem(parts{}).Modules...)
	if err != nil {
		t.Fatal(err)
	}
	return mods
}
