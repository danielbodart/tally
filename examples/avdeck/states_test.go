package main

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The states of the AV deck as the engine draws them, with a fake
// receiver: the layout of layout.json on the base page and on the sky
// page, the input list, an error and the progress of a press on the
// strip. The golden files are testdata/<state>.svg, with a PNG of each to
// look at. To record them again after a planned change, run the test
// with TALLY_UPDATE_GOLDEN=1 and look at the PNG files.

// receiver is a fake Denon: the test sets its status. A command that
// starts with a prefix of fail fails; one of block waits for release.
type receiver struct {
	mu      sync.Mutex
	states  chan denon.Status
	fail    string
	block   string
	release chan struct{}
	blocked chan struct{}
}

func (r *receiver) States() <-chan denon.Status { return r.states }
func (r *receiver) Close() error                { close(r.states); return nil }

func (r *receiver) Send(_ context.Context, cmd string) error {
	r.mu.Lock()
	fail, block := r.fail, r.block
	r.mu.Unlock()
	if fail != "" && cmd == fail {
		return errors.New("the receiver refused " + cmd)
	}
	if block != "" && cmd == block {
		r.blocked <- struct{}{}
		<-r.release
	}
	return nil
}

func room(input string) denon.Status {
	names := map[string]string{"SAT/CBL": "Sky", "MPLAY": "Google TV", "BD": "Blu-ray", "GAME": "Switch", "AUX2": "PC", "DVD": "PlayStation"}
	var inputs []denon.Input
	for _, c := range []string{"SAT/CBL", "MPLAY", "BD", "GAME", "AUX2", "DVD"} {
		inputs = append(inputs, denon.Input{Code: c, Label: names[c]})
	}
	return denon.Status{Online: true, Power: denon.On, Input: input, HasVolume: true, Volume: 45.5, HasMax: true, Max: 98,
		HasMute: true, SoundMode: "STEREO", Names: names, Inputs: inputs}
}

// recorder is an engine Surface that keeps the newest views and tells
// each change.
type recorder struct {
	mu      sync.Mutex
	keys    [config.KeyCount]view.Key
	panels  [config.DialCount]view.Panel
	changed chan struct{}
}

func (r *recorder) DrawKey(i int, k view.Key) {
	r.mu.Lock()
	r.keys[i] = k
	r.mu.Unlock()
	r.tell()
}

func (r *recorder) DrawPanel(i int, p view.Panel) {
	r.mu.Lock()
	r.panels[i] = p
	r.mu.Unlock()
	r.tell()
}

func (r *recorder) tell() {
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

func (r *recorder) SetLayout(theme.Layout) {}
func (r *recorder) SetBrightness(int)      {}
func (r *recorder) SetAsleep(bool)         {}

type deck struct {
	t   *testing.T
	e   *engine.Engine
	rec *recorder
	rcv *receiver
	cfg *config.Config
}

func newDeck(t *testing.T, progress bool) *deck {
	t.Helper()
	rcv := &receiver{states: make(chan denon.Status, 8), release: make(chan struct{}), blocked: make(chan struct{}, 1)}
	mods, err := module.NewRegistry(command.New(command.Options{}),
		denon.New(denon.Options{Dial: func(string, int, func(string)) denon.Conn { return rcv }}),
		cec.New(cec.Options{}), ir.New(ir.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load("layout.json", mods)
	if err != nil {
		t.Fatal(err)
	}
	if progress {
		l := cfg.Look()
		l.Theme.Strip.Progress = true
		cfg = cfg.WithLook(l)
	}
	d := &deck{t: t, rec: &recorder{changed: make(chan struct{}, 1)}, rcv: rcv, cfg: cfg}
	d.e = engine.New(cfg, engine.Deps{Surface: d.rec, Modules: mods, Clock: clock.NewFake(time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC))})
	t.Cleanup(d.e.Stop)
	d.e.Start()
	d.e.Settle()
	return d
}

// set gives the receiver a status and waits until the deck drew it:
// the input list shows its input as the input now. The module emits all
// its sources in one post, so the other slots drew too.
func (d *deck) set(s denon.Status) {
	d.rcv.states <- s
	want := s.Label(s.Input)
	for {
		d.e.Settle()
		d.rec.mu.Lock()
		l := d.rec.panels[1].List
		d.rec.mu.Unlock()
		if l.Cur == want && l.CurNow {
			return
		}
		<-d.rec.changed
	}
}

func (d *deck) feed(evs ...input.Event) {
	for _, ev := range evs {
		d.e.Feed(ev)
		d.e.Settle()
	}
}

func press(i int) []input.Event {
	return []input.Event{{Kind: input.KeyDown, Index: i}, {Kind: input.KeyUp, Index: i}}
}

// check draws the deck and compares it with testdata/<name>.svg.
func (d *deck) check(name string) {
	d.t.Helper()
	m, err := textwidth.New()
	if err != nil {
		d.t.Fatal(err)
	}
	r := render.Renderer{M: m, Layout: d.cfg.Theme}
	d.rec.mu.Lock()
	var keys [config.KeyCount]string
	var panels [config.DialCount]string
	for i, k := range d.rec.keys {
		keys[i] = r.Key(k)
	}
	for i, p := range d.rec.panels {
		panels[i] = r.Panel(p)
	}
	d.rec.mu.Unlock()
	got := r.Deck(keys, panels)
	path := filepath.Join("testdata", name+".svg")
	if os.Getenv("TALLY_UPDATE_GOLDEN") != "" {
		rs, err := raster.New()
		if err != nil {
			d.t.Fatal(err)
		}
		img, err := rs.Rasterize(got, 2)
		if err != nil {
			d.t.Fatal(err)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			d.t.Fatal(err)
		}
		if err := os.MkdirAll("testdata", 0o777); err != nil {
			d.t.Fatal(err)
		}
		for file, data := range map[string][]byte{path: []byte(got), strings.TrimSuffix(path, ".svg") + ".png": b.Bytes()} {
			if err := os.WriteFile(file, data, 0o666); err != nil {
				d.t.Fatal(err)
			}
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		d.t.Fatal(err)
	}
	if got != string(want) {
		d.t.Errorf("%s differs from %s", name, path)
	}
}

func TestStateIdle(t *testing.T) {
	d := newDeck(t, false)
	d.set(room("MPLAY"))
	d.check("idle")
}

// Sky live shows the sky page: the IR keys of the Sky puck.
func TestStateSkyPage(t *testing.T) {
	d := newDeck(t, false)
	d.set(room("SAT/CBL"))
	d.check("sky-page")
}

// A turn of the input dial moves its cursor two inputs on.
func TestStateInputListScrolled(t *testing.T) {
	d := newDeck(t, false)
	d.set(room("MPLAY"))
	d.feed(input.Event{Kind: input.DialTurn, Index: 1, Ticks: 2})
	d.check("input-list")
}

// A press of Blu-ray fails at the input: the strip shows the steps.
func TestStateErrorOnTheStrip(t *testing.T) {
	d := newDeck(t, false)
	d.set(room("MPLAY"))
	d.rcv.mu.Lock()
	d.rcv.fail = "SIBD"
	d.rcv.mu.Unlock()
	d.feed(press(2)...)
	d.check("strip-error")
}

// With theme.strip.progress, a press of PC shows its steps while the
// input command waits.
func TestStateProgressOnTheStrip(t *testing.T) {
	d := newDeck(t, true)
	d.set(room("MPLAY"))
	d.rcv.mu.Lock()
	d.rcv.block = "SIAUX2"
	d.rcv.mu.Unlock()
	for _, ev := range press(5) {
		d.e.Feed(ev)
	}
	<-d.rcv.blocked
	for {
		d.rec.mu.Lock()
		p := d.rec.panels[0]
		d.rec.mu.Unlock()
		if p.Kind == view.PanelStrip && p.Strip.Steps[1].Status == view.StepRunning {
			break
		}
		<-d.rec.changed
	}
	d.check("strip-progress")
	d.rcv.release <- struct{}{}
	d.e.Settle()
}
