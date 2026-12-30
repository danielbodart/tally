package main

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/cec/cectest"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/modules/ir/lirctest"
	"github.com/danielbodart/tally/internal/state"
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

// receiver is a fake Denon: the test sets its status. It takes PWON,
// PWSTANDBY and SI<code> as a receiver does, and tells the new status.
// A command equal to fail fails; the first one equal to block waits
// for release. Its states channel has no buffer: Send returns only when
// the module took the new status, so the status is on its way to the
// loop before the action waits for it.
type receiver struct {
	mu      sync.Mutex
	states  chan denon.Status
	st      denon.Status
	fail    string
	block   string
	release chan struct{}
	blocked chan struct{}
	sent    []string
}

func (r *receiver) States() <-chan denon.Status { return r.states }
func (r *receiver) Close() error                { close(r.states); return nil }

func (r *receiver) Send(_ context.Context, cmd string) error {
	r.mu.Lock()
	fail, block := r.fail, r.block
	r.sent = append(r.sent, cmd)
	if block == cmd {
		// It blocks once.
		r.block = ""
	}
	r.mu.Unlock()
	if fail != "" && cmd == fail {
		return errors.New("the receiver refused " + cmd)
	}
	if block != "" && cmd == block {
		r.blocked <- struct{}{}
		<-r.release
	}
	r.mu.Lock()
	st := r.st
	switch {
	case cmd == "PWON":
		st.Power = denon.On
	case cmd == "PWSTANDBY":
		st.Power = denon.Standby
	case strings.HasPrefix(cmd, "SI") && !strings.HasSuffix(cmd, "?"):
		st.Input = cmd[2:]
	default:
		r.mu.Unlock()
		return nil
	}
	r.st = st
	r.mu.Unlock()
	r.states <- st
	return nil
}

// commands gives the commands that the receiver got, with no query.
func (r *receiver) commands() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.sent {
		if !strings.HasSuffix(c, "?") {
			out = append(out, c)
		}
	}
	return out
}

// room gives the status of the play room's receiver with an input: the
// inputs in use, in the order of SSSOD (docs/av-control.md, "Telnet
// findings").
func room(input string) denon.Status {
	var inputs []denon.Input
	names := map[string]string{"CD": "CD"}
	for _, in := range [][2]string{{"DVD", "Playstation"}, {"BD", "Blu-ray"}, {"TV", "TV Audio"}, {"SAT/CBL", "Sky"},
		{"MPLAY", "Google TV"}, {"BT", "Bluetooth"}, {"GAME", "Switch"}, {"AUX1", "AUX1"}, {"AUX2", "PC"},
		{"TUNER", "Tuner"}, {"IRADIO", "Internet Radio"}, {"SERVER", "Media Server"}} {
		inputs = append(inputs, denon.Input{Code: in[0], Label: in[1]})
		names[in[0]] = in[1]
	}
	return denon.Status{Online: true, Power: denon.On, Input: input, HasVolume: true, Volume: 45.5, HasMax: true, Max: 98,
		HasMute: true, SoundMode: "STEREO", Names: names, Inputs: inputs}
}

// recorder is an engine Surface that keeps the newest views and tells
// each change.
type recorder struct {
	mu     sync.Mutex
	keys   [config.KeyCount]view.Key
	panels [config.DialCount]view.Panel
	// bigs counts the draws of a big view.
	bigs    int
	frame   view.Frame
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
	if p.Kind == view.PanelBig {
		r.bigs++
	}
	r.mu.Unlock()
	r.tell()
}

func (r *recorder) DrawStrip(f view.Frame) {
	r.mu.Lock()
	r.panels, r.frame = f.Panels, f
	for _, p := range f.Panels {
		if p.Kind == view.PanelBig {
			r.bigs++
		}
	}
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
	log *logs
}

// logs are the lines of the journal.
type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, s)
}

func (l *logs) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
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
	rcv := &receiver{states: make(chan denon.Status), release: make(chan struct{}), blocked: make(chan struct{}, 1)}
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
	// layout.json shows the progress on the strip; most tests do not.
	l := cfg.Look()
	l.Theme.Strip.Progress = progress
	cfg = cfg.WithLook(l)
	d := &deck{t: t, rec: &recorder{changed: make(chan struct{}, 1)}, rcv: rcv, bus: bus, ir: emitter, cfg: cfg,
		clk: clock.NewFake(time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)), log: &logs{}}
	d.e = engine.New(cfg, engine.Deps{Surface: d.rec, Modules: mods, Clock: d.clk, Log: d.log.add})
	t.Cleanup(d.e.Stop)
	d.e.Start()
	d.e.Settle()
	bus.Up(1)
	d.e.Settle()
	return d
}

// set gives the receiver its first status and waits until the deck
// drew it: the PlayStation key no longer shows OFFLINE. The module
// emits all its sources in one post, so the other slots drew too. A
// later status needs setUntil.
func (d *deck) set(s denon.Status) {
	d.setUntil(s, func(r *recorder) bool { return r.keys[6].Face.Sub != view.OfflineWord })
}

// setUntil gives the receiver a status and waits until done holds for
// what the deck drew.
func (d *deck) setUntil(s denon.Status, done func(*recorder) bool) {
	d.rcv.mu.Lock()
	d.rcv.st = s
	d.rcv.mu.Unlock()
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

// auto moves the clock by a second each time the deck has no work but
// parked work and a timer waits, until the end of the test: the IR unit
// waits between the frames of a code. It moves the clock only when the
// deck settled, so a timeout never fires before the work that it waits
// for: a fake device answers before the clock moves.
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
			d.e.Settle()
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

// until settles the deck until done holds: for a reply that comes from
// a goroutine of a fake device, which Settle does not count.
func (d *deck) until(done func() bool) {
	for !done() {
		d.e.Settle()
		runtime.Gosched()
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

// lap is where the ring of all that runs is in the pictures.
const lap = 0.3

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
		if k.Face.RingTone == theme.RunningTone {
			k.Face.Hold = lap
		}
		keys[i] = r.Key(k)
	}
	for i, p := range d.rec.panels {
		if p.Strip.Runs() {
			p.Strip.Lap = lap
		}
		panels[i] = r.Panel(p)
	}
	d.rec.mu.Unlock()
	golden(d.t, name, r.Deck(keys, panels))
}

// golden checks an SVG against testdata/<name>.svg. With
// TALLY_UPDATE_GOLDEN set it writes the SVG and a PNG at 2x.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".svg")
	if os.Getenv("TALLY_UPDATE_GOLDEN") != "" {
		rs, err := raster.New()
		if err != nil {
			t.Fatal(err)
		}
		img, err := rs.Rasterize(got, 2)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("testdata", 0o777); err != nil {
			t.Fatal(err)
		}
		for file, data := range map[string][]byte{path: []byte(got), strings.TrimSuffix(path, ".svg") + ".png": b.Bytes()} {
			if err := os.WriteFile(file, data, 0o666); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs from %s", name, path)
		if dir := os.Getenv("TALLY_GOT_DIR"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, name+".svg"), []byte(got), 0o666)
		}
	}
}

// sourceStates are the words of a source, each with the state that gives it.
var sourceStates = []struct{ word, name string }{
	{view.StandbyWord, "absent"}, {view.RunningWord, "running"}, {view.ReadyWord, "on"}, {view.LiveWord, "live"}, {view.FailedWord, "failed"},
}

// sourceFace gives the face of a source key in a state. ok is false for a
// state that the source cannot have: the PC is always on, and tally does not
// know the power of the PlayStation.
func sourceFace(ck *config.CommandKey, word, name string) (f view.Face, ok bool) {
	s := state.State{Name: name, As: map[string]string{"absent": face.StandbyState, "on": face.ReadyState}[name]}
	switch {
	case ck.ID == "PC" && word == view.StandbyWord, ck.ID == "PlayStation" && word == view.ReadyWord:
		return f, false
	case ck.ID == "PC" && word == view.ReadyWord, ck.ID == "PlayStation" && word == view.StandbyWord:
		s = state.New("idle")
	}
	f = face.Select(ck.Face, ck.States, s)
	switch word {
	case view.RunningWord:
		f.Hold, f.RingTone = lap, theme.RunningTone
	case view.FailedWord:
		f.Warn, f.Reason = true, f.Sub
	}
	return f, true
}

func isSource(ck *config.CommandKey) bool { return ck.ID != "All-off" && ck.ID != "Lights" }

// Each source has the same words. READY looks as STANDBY: only the word
// differs, because the PC is always on and must not distract.
func TestTheWordsOfTheSources(t *testing.T) {
	for _, k := range newDeck(t, false, nil).cfg.Keys {
		ck, ok := k.(*config.CommandKey)
		if !ok || !isSource(ck) {
			continue
		}
		for _, st := range sourceStates {
			f, ok := sourceFace(ck, st.word, st.name)
			if ok && f.Sub != st.word {
				t.Errorf("%s %s: the word is %q", ck.ID, st.word, f.Sub)
			}
			if quiet := st.word == view.StandbyWord || st.word == view.ReadyWord; ok && quiet && (f.Tone != "dim" || f.IconColor != "") {
				t.Errorf("%s %s: %+v", ck.ID, st.word, f)
			}
		}
	}
}

// The source keys on one sheet: a row for each source, and a column for
// each state. A live logo takes the brand colour of its state's "iconColor".
func TestSourceKeySheet(t *testing.T) {
	cfg := newDeck(t, false, nil).cfg
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	r := render.Renderer{M: m, Layout: cfg.Theme}
	const cell, gap, left, top = 120, 16, 150, 40
	var b strings.Builder
	rows := 0
	for _, k := range cfg.Keys {
		ck, ok := k.(*config.CommandKey)
		if !ok || !isSource(ck) {
			continue
		}
		y := top + rows*(cell+gap)
		b.WriteString(`<text x="16" y="` + strconv.Itoa(y+cell/2+6) + `" fill="#C8CCD4" font-family="` + theme.FontFamily + `" font-weight="600" font-size="20">` + ck.ID + `</text>`)
		for c, st := range sourceStates {
			f, ok := sourceFace(ck, st.word, st.name)
			if !ok {
				continue
			}
			b.WriteString(`<g transform="translate(` + strconv.Itoa(left+c*(cell+gap)) + ` ` + strconv.Itoa(y) + `)">` + innerSVG(r.Face(f, cell)) + `</g>`)
		}
		rows++
	}
	for c, st := range sourceStates {
		b.WriteString(`<text x="` + strconv.Itoa(left+c*(cell+gap)+cell/2) + `" y="26" text-anchor="middle" fill="#8A8F98" font-family="` + theme.FontFamily + `" font-weight="600" font-size="16" letter-spacing="1.5">` + strings.ToUpper(st.word) + `</text>`)
	}
	w, h := left+len(sourceStates)*(cell+gap), top+rows*(cell+gap)
	golden(t, "source-keys", `<svg xmlns="http://www.w3.org/2000/svg" width="`+strconv.Itoa(w)+`" height="`+strconv.Itoa(h)+`" viewBox="0 0 `+strconv.Itoa(w)+` `+strconv.Itoa(h)+`"><rect width="`+strconv.Itoa(w)+`" height="`+strconv.Itoa(h)+`" fill="#16181C"/>`+b.String()+`</svg>`)
}

// innerSVG gives the content of an SVG document, with no <svg> element.
func innerSVG(s string) string {
	if i := strings.IndexByte(s, '>'); strings.HasPrefix(s, "<svg") && i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSuffix(s, "</svg>")
}

func tap(x int) input.Event { return input.Event{Kind: input.StripTap, Index: x / 200, X: x} }

func push(dial int) []input.Event {
	return []input.Event{{Kind: input.DialDown, Index: dial}, {Kind: input.DialUp, Index: dial}}
}

func turn(dial, ticks int) input.Event {
	return input.Event{Kind: input.DialTurn, Index: dial, Ticks: ticks}
}

// strip gives the controls view that the strip shows.
// sliding tells if the newest frame of the strip is a part of a slide.
func (d *deck) sliding() bool {
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	return d.rec.frame.Slides()
}

func (d *deck) strip() view.Controls {
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	return d.rec.panels[0].Controls
}

// offNavigation shows the controls after the navigation of the source,
// so dial 3 lists the inputs again.
func (d *deck) offNavigation() {
	d.feed(turn(0, 1))
	d.clk.Advance(time.Second)
	d.e.Settle()
}

// Google TV is live: the strip shows its first controls.
func TestStateIdle(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	if c := d.strip().Row.Blocks[0]; c.Caption != "Google TV" || c.Label != "Navigation" || c.Pos != "2/5" || c.Above != "Quick access" || c.Below != "Transport" {
		t.Errorf("controls block %+v", c)
	}
	d.check("idle")
}

// Sky live does not change the keys: the input keys stay. The strip
// shows the navigation of the Sky puck. A push of dial 4 sends Back.
func TestStateSkyLive(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("SAT/CBL"))
	d.rec.mu.Lock()
	k := d.rec.keys[0].Face
	d.rec.mu.Unlock()
	if k.Sub != view.LiveWord {
		t.Fatalf("key 0 %+v", k)
	}
	d.check("sky-live")
	d.auto()
	d.feed(push(3)...)
	d.until(func() bool { return len(d.ir.Sent()) > 0 })
}

// The receiver has the Blu-ray input, but the player is asleep: the key
// shows ASLEEP, the input view has no dot, and the strip shows that
// nothing is live.
func TestStateBlurayAsleep(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("BD"))
	if c := d.strip().Row.Blocks[0]; c.Kind != view.BlockText {
		t.Errorf("the strip shows %+v", c)
	}
	d.check("bluray-asleep")
}

// The Blu-ray player is live: the strip shows its transport. A tap on
// Play sends the CEC key. The controls dial shows the next controls.
func TestStateBlurayLive(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "on"})
	d.set(room("BD"))
	d.check("bluray-live")
	d.bus.Sent()
	d.feed(tap(450))
	if sent := d.bus.Sent(); !slices.Contains(sent, "key 8 play-pause") {
		t.Errorf("Play sent %q", sent)
	}
	d.feed(turn(0, 1))
	d.clk.Advance(time.Second)
	d.e.Settle()
	if c := d.strip(); d.sliding() || c.Row.Blocks[0].Label != "Navigation" {
		t.Errorf("after a turn of the controls dial: %+v", c.Row.Blocks[0])
	}
}

// A turn of the controls dial is one slide of the strip. The controls
// block over dial 1 stays in place and shows the new name at once. The
// other three panels move together, also when a block gives its place
// to the small panel of its dial (Transport to Navigation: dial 2
// shows the volume).
func TestControlsSlideAsOne(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "on"})
	d.set(room("BD"))
	for _, want := range []struct {
		name string
		kind view.PanelKind
	}{{"Navigation", view.PanelLevel}, {"Menus", view.PanelControls}, {"Sound", view.PanelControls}} {
		d.feed(turn(0, 1))
		d.rec.mu.Lock()
		f := d.rec.frame
		d.rec.mu.Unlock()
		if f.Moving != [4]bool{false, true, true, true} || f.Dir != 1 {
			t.Errorf("to %s: moving %v, dir %d", want.name, f.Moving, f.Dir)
		}
		if b := f.Panels[0].Controls.Row.Blocks[0]; b.Label != want.name {
			t.Errorf("to %s: dial 1 shows %q", want.name, b.Label)
		}
		if k := f.Panels[1].Kind; k != want.kind {
			t.Errorf("to %s: dial 2 shows %v", want.name, k)
		}
		d.clk.Advance(time.Second)
		d.e.Settle()
		if d.sliding() {
			t.Errorf("to %s: the slide does not end", want.name)
		}
	}
}

// The receiver is on with an input of no source: nothing is live. The
// strip tells it, with the state of the room.
func TestStateNothingLive(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("TV"))
	d.check("nothing-live")
}

// The PC is always on, so its key has no STANDBY. But with no connection to
// the receiver a press cannot work, and the key and the strip tell it. A
// projector that cools down is off.
func TestTheWordsOfTheRoom(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "cooling", "googletv": "standby", "bluray": "standby"})
	standby := room("TV")
	standby.Power = denon.Standby
	d.set(room("TV"))
	for _, c := range []struct {
		name  string
		st    denon.Status
		pc    string
		strip string
	}{
		{"another input", room("CD"), view.ReadyWord, "Denon · ON, Projector · OFF, PC · ready"},
		{"no connection", denon.Status{}, view.OfflineWord, "Denon · offline, Projector · OFF, PC · offline"},
		{"standby", standby, view.ReadyWord, "Denon · OFF, Projector · OFF, PC · ready"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got string
			end := time.Now().Add(3 * time.Second)
			d.setUntil(c.st, func(r *recorder) bool {
				got = r.keys[5].Face.Sub + ":"
				row := r.frame.Panels[0].Controls.Row
				for _, b := range row.Blocks[:row.Count] {
					if b.Kind == view.BlockStatus {
						got += strings.Join([]string{b.Parts[0], b.Parts[1], b.Parts[3]}, ", ")
					}
				}
				return got == c.pc+":"+c.strip || time.Now().After(end)
			})
			if got != c.pc+":"+c.strip {
				t.Errorf("%q", got)
			}
		})
	}
}

// A turn of the volume dial shows the big volume view, for 2 s after
// the last turn.
func TestStateVolumeView(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.feed(turn(1, 2))
	d.rec.mu.Lock()
	p := d.rec.panels[0]
	d.rec.mu.Unlock()
	if p.Kind != view.PanelBig || p.Big.Kind != view.BigLevel {
		t.Fatalf("the strip shows %+v", p)
	}
	d.check("volume-view")
	d.clk.Advance(2 * time.Second)
	d.e.Settle()
	if p := d.rec.panels[0]; p.Kind != view.PanelControls {
		t.Errorf("the view did not close: %+v", p.Kind)
	}
}

// The input view: the first turn shows the input now (Google TV). Eight
// steps on, the highlight passes the end of the list: the row wraps
// round, and a seam marks where Media Server joins Playstation. At the
// end of the hold time the view selects Playstation.
func TestStateInputView(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.offNavigation()
	d.feed(turn(2, 1))
	d.rec.mu.Lock()
	b := d.rec.panels[0].Big
	d.rec.mu.Unlock()
	if !b.Tiles[3].Selected || !b.Tiles[3].Now || !b.Tiles[3].Live || b.Tiles[3].Name != "Google TV" {
		t.Fatalf("first turn: %+v", b.Tiles[3])
	}
	d.feed(turn(2, 7), turn(2, 1))
	d.check("input-view")
	d.rec.mu.Lock()
	b = d.rec.panels[0].Big
	d.rec.mu.Unlock()
	if !b.Tiles[3].Seam || !b.Tiles[3].Selected || b.Tiles[3].Name != "Playstation" {
		t.Errorf("after the wrap: %+v", b.Tiles)
	}
	d.clk.Advance(2 * time.Second)
	d.e.Settle()
	if got := d.rcv.commands(); !slices.Contains(got, "SIDVD") {
		t.Errorf("the end of the hold time sent %q", got)
	}
}

// One step back from the first controls, the strip shows "Quick access":
// the controls block over dial 1, and the small panels of the other
// dials. A turn of the volume still shows the big view, which then goes
// back to the small panel.
func TestQuickAccess(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.feed(turn(0, -1))
	d.clk.Advance(time.Second)
	d.e.Settle()
	d.rec.mu.Lock()
	ctl, vol, list, bright := d.rec.panels[0], d.rec.panels[1].Kind, d.rec.panels[2].Kind, d.rec.panels[3].Kind
	d.rec.mu.Unlock()
	if c := ctl.Controls.Row.Blocks[0]; ctl.Kind != view.PanelControls || c.Label != "Quick access" || c.Above != "" || c.Below != "Navigation" {
		t.Fatalf("dial 1 shows %+v", ctl)
	}
	if vol != view.PanelLevel || list != view.PanelList || bright != view.PanelLevel {
		t.Fatalf("panels %v %v %v", vol, list, bright)
	}
	d.check("quick-access")
	d.feed(turn(1, 1))
	d.rec.mu.Lock()
	k := d.rec.panels[0].Kind
	d.rec.mu.Unlock()
	if k != view.PanelBig {
		t.Errorf("no big view over Quick access: %v", k)
	}
	d.clk.Advance(2 * time.Second)
	d.e.Settle()
	d.rec.mu.Lock()
	vol = d.rec.panels[1].Kind
	d.rec.mu.Unlock()
	if vol != view.PanelLevel {
		t.Errorf("after the big view, dial 2 shows %v", vol)
	}
	// The controls dial goes back to the first controls.
	d.feed(push(0)...)
	d.clk.Advance(time.Second)
	d.e.Settle()
	if c := d.strip().Row.Blocks[0]; c.Label != "Navigation" {
		t.Errorf("after a push %+v", c)
	}
}

// The navigation gives dials 3 and 4 to the Sky puck. Dial 2 shows its
// volume panel, and a turn of it shows the big volume view. A turn to
// the right steps up. A step goes at once; the steps after it wait for
// the rate, and drop when the dial stops. Each step and each drop goes
// to the log.
func TestNavigation(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("SAT/CBL"))
	d.auto()
	// The strip shows the Sky controls when the bus says the puck is on.
	d.until(func() bool { return d.strip().Row.Blocks[0].Caption == "Sky" })
	d.until(func() bool { c := d.strip(); return !d.sliding() && c.Row.Blocks[0].Label == "Navigation" })
	d.rec.mu.Lock()
	vol := d.rec.panels[1].Kind
	d.rec.mu.Unlock()
	if vol != view.PanelLevel {
		t.Fatalf("dial 2 shows %v", vol)
	}
	d.check("navigation")
	count := func(step string) int {
		n := 0
		for _, l := range d.log.all() {
			if l == "Sky navigation: ir.send sky "+step+": sent, no check" {
				n++
			}
		}
		return n
	}
	d.feed(turn(2, 3))
	// The clock moves by a second at a time, so the stop of the dial and
	// the rate can fire in the same move: some steps drop, or all go.
	d.until(func() bool {
		return count("up") == 3 || count("up") > 0 && slices.ContainsFunc(d.log.all(), func(s string) bool { return strings.Contains(s, "dropped") })
	})
	if n := count("up"); n < 1 || n > 3 || count("down") != 0 {
		t.Errorf("%d steps up went; log %q", n, d.log.all())
	}
	// A push drops a step that waits: wait for each step. The engine
	// test TestNavigationDials checks a turn to the left of dial 3.
	d.feed(push(2)...)
	d.until(func() bool { return count("ok") == 1 })
	d.feed(turn(3, -1))
	d.until(func() bool { return count("left") == 1 })
	d.feed(push(3)...)
	d.until(func() bool { return count("back") == 1 })
	// Other controls give dial 3 its job back: the input list.
	d.rec.mu.Lock()
	bigs := d.rec.bigs
	d.rec.mu.Unlock()
	d.feed(turn(0, 1), turn(2, 1))
	d.until(func() bool {
		d.rec.mu.Lock()
		defer d.rec.mu.Unlock()
		return d.rec.bigs > bigs
	})
}

// A turn of the volume over the navigation shows the big view over the
// whole strip.
func TestVolumeBigOverTheNavigation(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("SAT/CBL"))
	d.until(func() bool { c := d.strip(); return !d.sliding() && c.Row.Blocks[0].Label == "Navigation" })
	d.feed(turn(1, -3))
	d.rec.mu.Lock()
	p := d.rec.panels[0]
	d.rec.mu.Unlock()
	if p.Kind != view.PanelBig || p.Big.Kind != view.BigLevel {
		t.Fatalf("the strip shows %+v", p.Kind)
	}
	d.check("volume-big")
	d.clk.Advance(2 * time.Second)
	d.e.Settle()
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	if d.rec.panels[1].Kind != view.PanelLevel || d.rec.panels[2].Kind != view.PanelControls {
		t.Errorf("after the hold time: %v %v", d.rec.panels[1].Kind, d.rec.panels[2].Kind)
	}
}

// A tap on the input view closes it, with no select.
func TestInputViewTapCloses(t *testing.T) {
	d := newDeck(t, false, evening)
	d.set(room("MPLAY"))
	d.offNavigation()
	d.feed(turn(2, 1), turn(2, 2), tap(100))
	d.clk.Advance(3 * time.Second)
	d.e.Settle()
	if got := d.rcv.commands(); len(got) != 0 {
		t.Errorf("the receiver got %q", got)
	}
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

// queue gives the work queue that the strip shows, or false.
func (d *deck) queue() (view.Strip, bool) {
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	for _, p := range d.rec.panels {
		if p.Kind != view.PanelStrip {
			return view.Strip{}, false
		}
	}
	return d.rec.panels[0].Strip, true
}

// entries gives the name and the status of each entry of a queue.
func entries(s view.Strip) string {
	var out []string
	for _, st := range s.Steps[:s.Count] {
		out = append(out, st.Name+"="+strconv.Itoa(int(st.Status)))
	}
	return strings.Join(out, " ")
}

// A press of Sky while nothing plays: the input fails. The queue shows
// a block for each task: Denon on and Projector on are done (the two
// were on), the input failed, and the IR code to the puck goes out.
func TestStateQueueTasks(t *testing.T) {
	d := newDeck(t, true, map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("TV"))
	d.rcv.mu.Lock()
	d.rcv.fail = "SISAT/CBL"
	d.rcv.mu.Unlock()
	d.feed(press(0)...)
	want := "Sky on=1 Projector on=2 Input SAT/CBL=3 Denon on=2"
	var got string
	deadline := time.Now().Add(3 * time.Second)
	d.until(func() bool {
		s, ok := d.queue()
		got = entries(s)
		if time.Now().After(deadline) {
			t.Fatalf("queue %v %q", ok, got)
		}
		return ok && got == want
	})
	d.check("queue-tasks")
}

// A press of Sky shows its tasks while the input command waits. Five
// tasks do not fit: the work that runs shows first, then the tasks that ended
// last.
func TestStateQueueOverflow(t *testing.T) {
	d := newDeck(t, true, evening)
	d.set(room("MPLAY"))
	d.rcv.mu.Lock()
	d.rcv.block = "SISAT/CBL"
	d.rcv.mu.Unlock()
	for _, ev := range press(0) {
		d.e.Feed(ev)
	}
	<-d.rcv.blocked
	// The receiver holds the input command, so the deck does not settle:
	// wait for the draws.
	want := "Sky on=1 Input SAT/CBL=1 Google TV standby=2 Projector on=2"
	for {
		s, ok := d.queue()
		if ok && entries(s) == want {
			break
		}
		select {
		case <-d.rec.changed:
		case <-time.After(3 * time.Second):
			t.Fatalf("queue %v %q", ok, entries(s))
		}
	}
	d.check("queue-overflow")
	d.auto()
	d.rcv.release <- struct{}{}
	d.e.Settle()
}

// A hold of All off runs its steps: the key shows RUNNING and the strip
// shows the progress, with the title "All off · Pi stays on".
func TestStateAllOffRunning(t *testing.T) {
	d := newDeck(t, true, evening)
	d.set(room("MPLAY"))
	d.rcv.mu.Lock()
	d.rcv.block = "PWSTANDBY"
	d.rcv.mu.Unlock()
	d.feed(input.Event{Kind: input.KeyDown, Index: 3})
	d.clk.Advance(time.Second)
	<-d.rcv.blocked
	// The CEC step polls each device until it says standby: the clock
	// moves until it confirmed them all.
	// The deck draws the strip a part at a time: wait for all parts.
	for {
		d.rec.mu.Lock()
		k, ps := d.rec.keys[3].Face, d.rec.panels
		d.rec.mu.Unlock()
		last := ps[3].Strip
		last.Part = 0
		if q, ok := d.queue(); k.Sub == view.RunningWord && ok && entries(q) == "Denon standby=1 Devices standby=2" && last == q {
			break
		}
		// The clock moves only when the deck drew nothing for a time, so
		// it goes no further than it must.
		select {
		case <-d.rec.changed:
		case <-time.After(20 * time.Millisecond):
			d.clk.Advance(500 * time.Millisecond)
		}
	}
	d.rec.mu.Lock()
	title := d.rec.panels[0].Strip.Title
	d.rec.mu.Unlock()
	if title != "All off · Pi stays on" {
		t.Errorf("title %q", title)
	}
	d.check("all-off-running")
	d.auto()
	d.rcv.release <- struct{}{}
	d.feed(input.Event{Kind: input.KeyUp, Index: 3})
}

// The PC is the Pi that the deck runs on: it never turns off. So when
// everything else is off, All off shows OFF while the PC shows READY.
func TestAllOffIgnoresThePC(t *testing.T) {
	d := newDeck(t, false, asleep)
	s := room("AUX2")
	s.Power = denon.Standby
	d.setUntil(s, func(r *recorder) bool { return r.keys[3].Face.Sub == view.StandbyWord })
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	if f := d.rec.keys[5].Face; f.Sub != view.ReadyWord {
		t.Errorf("PC %+v", f)
	}
	if f := d.rec.keys[3].Face; f.Sub != view.StandbyWord || f.Tone != "dim" {
		t.Errorf("All off %+v", f)
	}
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
	d.setUntil(s, func(r *recorder) bool { return r.keys[3].Face.Sub == view.StandbyWord })
	d.check("all-asleep")
}

// The Sky key sends the IR power code only when the puck is not on: the
// code is a toggle. Then it waits until the puck says on, so the press
// ends only when the puck is awake.
func TestSkyKeyWakesThePuckOnce(t *testing.T) {
	for power, frames := range map[string]bool{"": true, "standby": true, "on": false, "warming": false} {
		d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": power})
		d.set(room("MPLAY"))
		d.auto()
		d.feed(press(0)...)
		if frames {
			d.until(func() bool { return len(d.ir.Sent()) > 0 })
		}
		// The puck wakes at the code, or ends its warm-up.
		sky := devices[2]
		c := sky.d
		c.Power = "on"
		d.bus.Wake(sky.la, c)
		d.until(func() bool {
			return slices.ContainsFunc(d.log.all(), func(s string) bool {
				return strings.HasPrefix(s, "Sky: wait cec.power sky on: done") || strings.HasPrefix(s, "Sky press")
			})
		})
		if got := len(d.ir.Sent()) > 0; got != frames {
			t.Errorf("sky %q: sent %d frames", power, len(d.ir.Sent()))
		}
		for _, l := range d.log.all() {
			if strings.HasPrefix(l, "Sky press") {
				t.Errorf("sky %q: the press failed: %s", power, l)
			}
		}
	}
}

// The first trial: everything is off, and the Denon is in standby with
// the input SAT/CBL. A press of Blu-ray turns the Denon on, and the HDMI
// link drops for a time. The CEC steps wait for the link; the input step
// does not wait for them. At the end, each key shows the state of its
// device.
func TestBlurayPressWhileTheLinkDrops(t *testing.T) {
	d := newDeck(t, false, asleep)
	s := room("SAT/CBL")
	s.Power = denon.Standby
	d.setUntil(s, func(r *recorder) bool { return r.keys[3].Face.Sub == view.StandbyWord })
	d.bus.Sent()
	d.bus.Down("/dev/cec0 lost its HDMI link")
	d.e.Settle()
	d.feed(press(2)...)
	d.until(func() bool { return len(d.rcv.commands()) >= 2 })
	if got := d.rcv.commands(); !slices.Equal(got, []string{"PWON", "SIBD"}) {
		t.Errorf("the receiver got %q", got)
	}
	if sent := d.bus.Sent(); len(sent) != 0 {
		t.Errorf("sent while the link is down: %q", sent)
	}
	// The link comes back. The player wakes, as a real one does on its
	// power-on key.
	d.bus.SetPower(8, "on")
	d.bus.Up(1)
	d.e.Settle()
	var cmds []string
	for _, c := range d.bus.Sent() {
		if !strings.Contains(c, "?") {
			cmds = append(cmds, c)
		}
	}
	if !slices.Contains(cmds, "image-view-on 0") || !slices.Contains(cmds, "key 8 power-on") {
		t.Errorf("the bus got %q", cmds)
	}
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	if p := d.rec.panels[0]; p.Kind == view.PanelStrip {
		t.Errorf("the press failed: %+v", p.Strip)
	}
	want := map[int]string{0: view.StandbyWord, 2: view.LiveWord, 6: view.StandbyWord}
	for i, sub := range want {
		if f := d.rec.keys[i].Face; f.Sub != sub {
			t.Errorf("key %d: %+v, want %q", i, f, sub)
		}
	}
	if f := d.rec.keys[6].Face; f.Tone != "dim" {
		t.Errorf("PlayStation: %+v", f)
	}
	if c := d.rec.panels[0].Controls.Row.Blocks[0]; c.Caption != "Blu-ray" {
		t.Errorf("the strip shows %+v", c)
	}
}

// A press of Google TV while Sky is live puts the Sky puck in standby,
// and no other device: the Blu-ray player is in standby already, the
// Switch is off the bus, and the projector and the Denon stay on.
func TestInputKeyPutsTheOtherSourcesInStandby(t *testing.T) {
	d := newDeck(t, false, map[string]string{"projector": "on", "denon": "on", "sky": "on", "googletv": "standby", "bluray": "standby"})
	d.set(room("SAT/CBL"))
	d.auto()
	d.bus.Sent()
	d.feed(press(1)...)
	var standby []string
	d.until(func() bool {
		for _, c := range d.bus.Sent() {
			if strings.HasPrefix(c, "standby") {
				standby = append(standby, c)
			}
		}
		return slices.ContainsFunc(d.log.all(), func(s string) bool { return strings.HasPrefix(s, "GoogleTV: cec.standby sky: confirmed") })
	})
	if !slices.Equal(standby, []string{"standby 4"}) {
		t.Errorf("standby went to %q; log %q", standby, d.log.all())
	}
}

// switchWaits is the room when Dan presses Switch: Google TV played,
// the projector and the Denon are on, and the Switch sleeps off the bus.
var switchWaits = map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "standby"}

// step moves the clock a second at a time, at most limit times, until
// done holds for what the deck drew.
func (d *deck) step(limit time.Duration, done func(*recorder) bool) {
	d.t.Helper()
	for waited := time.Duration(0); ; waited += time.Second {
		d.e.Settle()
		d.rec.mu.Lock()
		ok := done(d.rec)
		d.rec.mu.Unlock()
		if ok {
			return
		}
		if waited > limit {
			d.t.Fatalf("not in %s; log %q", limit, d.log.all())
		}
		d.clk.Advance(time.Second)
	}
}

// await waits, with no move of the clock, until done holds for what the
// deck drew: for the replies of the fake devices, which Settle does not
// count.
func (d *deck) await(done func(*recorder) bool) {
	d.t.Helper()
	for {
		d.e.Settle()
		d.rec.mu.Lock()
		ok := done(d.rec)
		d.rec.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-d.rec.changed:
		case <-time.After(3 * time.Second):
			d.t.Fatalf("never; log %q", d.log.all())
		}
	}
}

// queueIs tells if the strip shows the work queue with these entries.
func (d *deck) queueIs(want string) func(*recorder) bool {
	return func(r *recorder) bool {
		s := r.panels[0].Strip
		return r.panels[0].Kind == view.PanelStrip && entries(s) == want
	}
}

// A press of Switch while the Switch sleeps: CEC cannot wake it, so the
// task "Switch on" waits for its proof and tells what to do: "Press its
// power button". The key shows RUNNING.
func TestStateSwitchWaiting(t *testing.T) {
	d := newDeck(t, true, switchWaits)
	d.set(room("MPLAY"))
	d.feed(press(4)...)
	d.await(d.queueIs("Switch on=1 Projector on=2 Input GAME=2 Denon on=2"))
	d.clk.Advance(200 * time.Millisecond)
	d.await(func(r *recorder) bool { return r.keys[4].Face.Sub == view.RunningWord })
	d.rec.mu.Lock()
	hint := d.rec.panels[0].Strip.Steps[0].Hint
	d.rec.mu.Unlock()
	if hint != "Press its power button" {
		t.Errorf("hint %q", hint)
	}
	d.check("switch-waiting")
}

// Nobody presses the power button of the Switch: after 120 s the task
// fails. The strip keeps the steps with the reason, and the Switch key shows
// FAILED with the failure border. A turn of the volume dial keeps both. When the
// Switch comes on after all, both go.
func TestStateSwitchFailed(t *testing.T) {
	d := newDeck(t, true, switchWaits)
	d.set(room("MPLAY"))
	d.feed(press(4)...)
	d.step(3*time.Minute, func(r *recorder) bool {
		f := r.keys[4].Face
		return d.queueIs("Switch on=3 Projector on=2 Input GAME=2 Denon on=2")(r) && f.Warn && f.Reason == view.FailedWord
	})
	d.rec.mu.Lock()
	reason := d.rec.panels[0].Strip.Steps[0].Detail
	d.rec.mu.Unlock()
	if reason != "did not turn on in 120 s" {
		t.Errorf("reason %q", reason)
	}
	d.check("switch-failed")
	d.feed(turn(1, 1))
	d.step(time.Minute, d.queueIs("Switch on=3 Projector on=2 Input GAME=2 Denon on=2"))
	sw := devices[4]
	c := sw.d
	c.Power = "on"
	d.bus.Wake(sw.la, c)
	d.step(10*time.Second, func(r *recorder) bool {
		f := r.keys[4].Face
		return f.Sub == view.LiveWord && !f.Warn && r.panels[0].Kind != view.PanelStrip
	})
}

// Dan presses the power button in time: the Switch joins the bus and
// tells "on". The task is done, and the key shows no failure.
func TestSwitchComesOnInTime(t *testing.T) {
	d := newDeck(t, true, switchWaits)
	d.set(room("MPLAY"))
	d.feed(press(4)...)
	d.await(d.queueIs("Switch on=1 Projector on=2 Input GAME=2 Denon on=2"))
	d.clk.Advance(30 * time.Second)
	sw := devices[4]
	c := sw.d
	c.Power = "on"
	d.bus.Wake(sw.la, c)
	d.step(10*time.Second, func(r *recorder) bool {
		s := r.panels[0].Strip
		return r.panels[0].Kind == view.PanelStrip && strings.Contains(entries(s), "Switch on=2")
	})
	d.step(10*time.Second, func(r *recorder) bool { return r.keys[4].Face.Sub == view.LiveWord })
	d.rec.mu.Lock()
	defer d.rec.mu.Unlock()
	if f := d.rec.keys[4].Face; f.Warn {
		t.Errorf("Switch key %+v", f)
	}
}

// Google TV and Blu-ray turn on by CEC. When a player does not come on,
// cec.on fails after 120 s, and its key shows FAILED too.
func TestACECSourceThatStaysOffFails(t *testing.T) {
	for _, k := range []struct {
		key int
		id  string
	}{{1, "googletv"}, {2, "bluray"}} {
		d := newDeck(t, true, map[string]string{"projector": "on", "denon": "on", "googletv": "standby", "bluray": "standby"})
		d.set(room("AUX2"))
		d.bus.Stubborn(true)
		d.feed(press(k.key)...)
		d.step(3*time.Minute, func(r *recorder) bool { f := r.keys[k.key].Face; return f.Warn && f.Reason == view.FailedWord })
		d.rec.mu.Lock()
		s := d.rec.panels[0].Strip
		d.rec.mu.Unlock()
		if !slices.ContainsFunc(s.Steps[:s.Count], func(st view.StripStep) bool { return strings.Contains(st.Detail, k.id+" is still standby") }) {
			t.Errorf("%s: strip %+v", k.id, s)
		}
	}
}
