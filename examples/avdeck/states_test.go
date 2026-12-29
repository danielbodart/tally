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
	"github.com/danielbodart/tally/internal/modules/cec/cectest"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/modules/ir/lirctest"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The states of the AV deck as the engine draws them, with a fake
// receiver, a fake CEC bus and a fake IR unit: the layout of layout.json on the base page and on the sky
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
	bus *cectest.Bus
	ir  *lirctest.Device
	clk *clock.Fake
	cfg *config.Config
}

// The devices of the play room on the CEC bus, by logical address, as
// layout.json names their paths.
var devices = []struct {
	id string
	la int
	d  cectest.Device
}{
	{"projector", 0, cectest.Device{Path: "0.0.0.0", Type: "tv"}},
	{"denon", 5, cectest.Device{Path: "1.0.0.0", Name: "AVR-X2300W", Type: "audio"}},
	{"sky", 4, cectest.Device{Path: "1.1.0.0", Name: "Sky", Type: "playback"}},
	{"bluray", 8, cectest.Device{Path: "1.3.0.0", Name: "BD", Type: "playback"}},
	{"switch", 11, cectest.Device{Path: "1.4.0.0", Name: "NintendoSwitch", Type: "playback"}},
	{"googletv", 3, cectest.Device{Path: "1.5.0.0", Name: "Google TV", Type: "tuner"}},
}

// evening is the power of each device while the room is in use: Google
// TV plays on the projector, the Sky puck and the Switch are in deep
// standby (off the bus).
var evening = map[string]string{"projector": "on", "denon": "on", "googletv": "on", "bluray": "standby"}

// asleep is the power of each device at night.
var asleep = map[string]string{"projector": "standby", "denon": "standby", "googletv": "standby", "bluray": "standby"}

func newDeck(t *testing.T, progress bool, power map[string]string) *deck {
	t.Helper()
	rcv := &receiver{states: make(chan denon.Status, 8), release: make(chan struct{}), blocked: make(chan struct{}, 1)}
	bus := cectest.New()
	for _, dv := range devices {
		if p := power[dv.id]; p != "" {
			c := dv.d
			c.Power = p
			bus.Place(dv.la, c)
		}
	}
	emitter := lirctest.New("/dev/lirc0", lirctest.MCE())
	mods, err := module.NewRegistry(command.New(command.Options{}),
		denon.New(denon.Options{Dial: func(string, int, func(string)) denon.Conn { return rcv }}),
		cec.New(cec.Options{Open: bus.Open}), ir.New(ir.Options{Open: func(string) (ir.Device, error) { return emitter.Open() }}))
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
	d := &deck{t: t, rec: &recorder{changed: make(chan struct{}, 1)}, rcv: rcv, bus: bus, ir: emitter, cfg: cfg,
		clk: clock.NewFake(time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC))}
	d.e = engine.New(cfg, engine.Deps{Surface: d.rec, Modules: mods, Clock: d.clk})
	t.Cleanup(d.e.Stop)
	d.e.Start()
	d.e.Settle()
	bus.Up(1)
	d.e.Settle()
	return d
}

// set gives the receiver a status and waits until the deck drew it:
// the input list shows its input as the input now. The module emits all
// its sources in one post, so the other slots drew too.
func (d *deck) set(s denon.Status) {
	want := s.Label(s.Input)
	d.setUntil(s, func(r *recorder) bool { return r.panels[1].List.Cur == want && r.panels[1].List.CurNow })
}

// setUntil gives the receiver a status and waits until done holds for
// what the deck drew.
func (d *deck) setUntil(s denon.Status, done func(*recorder) bool) {
	d.rcv.states <- s
	for {
		d.e.Settle()
		d.rec.mu.Lock()
		ok := done(d.rec)
		d.rec.mu.Unlock()
		if ok {
			return
		}
		<-d.rec.changed
	}
}

// auto moves the clock by a second each time a timer waits, until the
// end of the test: the IR unit waits between the frames of a code.
func (d *deck) auto() {
	yield := func() <-chan struct{} {
		done := make(chan struct{})
		go close(done)
		return done
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-yield():
			}
			if d.clk.Pending() > 0 {
				d.clk.Advance(time.Second)
			}
		}
	}()
	d.t.Cleanup(func() {
		close(stop)
		<-done
	})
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
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.check("idle")
}

// Sky live shows the sky page: the IR keys of the Sky puck.
func TestStateSkyPage(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("SAT/CBL"))
	d.check("sky-page")
}

// A turn of the input dial moves its cursor two inputs on.
func TestStateInputListScrolled(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.feed(input.Event{Kind: input.DialTurn, Index: 1, Ticks: 2})
	d.check("input-list")
}

// A press of Blu-ray fails at the input: the strip shows the steps.
func TestStateErrorOnTheStrip(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.rcv.mu.Lock()
	d.rcv.fail = "SIBD"
	d.rcv.mu.Unlock()
	d.feed(press(2)...)
	d.check("strip-error")
}

// With theme.strip.progress, a press of Sky shows its steps while the
// input command waits: with the tests of its two ifs.
func TestStateProgressOnTheStrip(t *testing.T) {
	d := newDeck(t, true, evening)
	d.set(room("MPLAY"))
	d.rcv.mu.Lock()
	d.rcv.block = "SISAT/CBL"
	d.rcv.mu.Unlock()
	for _, ev := range press(0) {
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
	d.auto()
	d.rcv.release <- struct{}{}
	d.e.Settle()
}

// The Sky puck wakes: the receiver still shows Google TV, and the Sky
// key shows the power of the puck.
func TestStateSkyWaking(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": "warming", "googletv": "on", "bluray": "standby"})
	d.set(room("MPLAY"))
	d.check("sky-waking")
}

// At night each device is asleep, and the receiver is in standby.
func TestStateAllAsleep(t *testing.T) {
	d := newDeck(t, false, asleep)
	s := room("MPLAY")
	s.Power = denon.Standby
	d.setUntil(s, func(r *recorder) bool { return r.keys[3].Face.Sub == "OFF" })
	d.check("all-asleep")
}

// The Sky key sends the IR power code only when the puck is not on: the
// code is a toggle.
func TestSkyKeyWakesThePuckOnce(t *testing.T) {
	for power, frames := range map[string]bool{"": true, "standby": true, "on": false, "warming": false} {
		d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": power})
		d.set(room("MPLAY"))
		d.auto()
		d.feed(press(0)...)
		if got := len(d.ir.Sent()) > 0; got != frames {
			t.Errorf("sky %q: sent %d frames", power, len(d.ir.Sent()))
		}
		d.rec.mu.Lock()
		p := d.rec.panels[0]
		d.rec.mu.Unlock()
		if p.Kind == view.PanelStrip {
			t.Errorf("sky %q: the press failed: %+v", power, p.Strip)
		}
	}
}
