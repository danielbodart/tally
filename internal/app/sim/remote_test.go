package sim

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/internal/testkit"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/view"
)

// directDenon is a connection to the Denon of a room with no TCP, so the
// fake clock cannot run ahead of it.
type directDenon struct {
	r      *Room
	mu     sync.Mutex
	states chan denon.Status
	closed bool
}

func dialDirect(r *Room) *directDenon {
	c := &directDenon{r: r, states: make(chan denon.Status, 1)}
	r.lock()
	r.push = func([]string) { c.tell() }
	r.unlock()
	c.tell()
	return c
}

func (c *directDenon) tell() {
	c.r.mu.Lock() // not lock: the room calls this in its unlock
	d := c.r.denon
	c.r.mu.Unlock()
	s := denon.Status{Online: true, Power: denon.Standby, Input: d.input, HasVolume: true, Volume: d.volume,
		HasMute: true, Muted: d.muted, SoundMode: d.soundMode}
	if d.on {
		s.Power = denon.On
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case <-c.states:
	default:
	}
	c.states <- s
}

func (c *directDenon) States() <-chan denon.Status { return c.states }

func (c *directDenon) Send(_ context.Context, cmd string) error {
	if len(c.r.denonLine(cmd)) > 0 {
		c.tell()
	}
	return nil
}

func (c *directDenon) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.states)
	}
	return nil
}

// shown keeps the newest book on its way to the player.
type shown struct {
	*player.Player
	mu   sync.Mutex
	book view.Book
}

func (s *shown) Show(b view.Book) {
	s.mu.Lock()
	s.book = b
	s.mu.Unlock()
	s.Player.Show(b)
}

// sub gives the state word of an item of the sources, or "" while an app
// is open.
func (s *shown) sub(item int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.book.Pages) == 0 || len(s.book.Pages[0].Items) <= item {
		return ""
	}
	return s.book.Pages[0].Items[item].Face.Sub
}

// The places of some sources on the first page of the remote, and on the
// deck.
const (
	blurayItem, pcItem = 2, 4
	blurayKey, pcKey   = 2, 5
)

// deckTape keeps the newest views of the deck, and tells each key that it
// draws.
type deckTape struct {
	*testkit.Surface
	mu    sync.Mutex
	keys  map[int]view.Key
	strip view.Panel // the left one
	drew  func(i int, k view.Key)
}

func (d *deckTape) DrawKey(i int, k view.Key) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.keys[i] = k
	if d.drew != nil {
		d.drew(i, k)
	}
}

func (d *deckTape) DrawStrip(f view.Frame) { d.DrawPanel(0, f.Panels[0]) }

func (d *deckTape) DrawPanel(i int, p view.Panel) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i == 0 {
		d.strip = p
	}
}

func (d *deckTape) sub(i int) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.keys[i].Face.Sub
}

// left gives the left panel of the strip.
func (d *deckTape) left() view.Panel {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.strip
}

// avRoom is the AV deck of examples/avdeck and a remote, on one tally, in a
// simulated room. The net of the remote loses, repeats and delays frames.
type avRoom struct {
	t      *testing.T
	clk    *clock.Fake
	eng    *engine.Engine
	room   *Room
	deck   *deckTape
	sofa   *shown
	remote *playertest.Player
	sleep  func() // stops the remote
	ras    *raster.Rasterizer

	mu   sync.Mutex
	logs []string
}

// newAVRoom makes the room. All is off, and the Denon has this input.
func newAVRoom(t *testing.T, denonInput string) *avRoom { return newAVRoomWith(t, denonInput, "") }

// newAVRoomWith has another key in the place of Lights, if it is not "".
func newAVRoomWith(t *testing.T, denonInput, key string) *avRoom {
	t.Helper()
	r := &avRoom{t: t, clk: clock.NewFake(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))}
	r.room = New(Options{Clock: r.clk, Timings: testTimings(), Log: r.log})
	r.room.denon.input = denonInput
	d := r.room.Drivers()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	mods, err := module.NewRegistry(command.New(command.Options{}),
		denon.New(denon.Options{Dial: func(string, int, func(string)) denon.Conn { return dialDirect(r.room) }}),
		cec.New(d.CEC), ir.New(d.IR), hid.New(hid.LogOnly()))
	must(err)
	layout, err := os.ReadFile("../../../examples/avdeck/layout.json")
	must(err)
	if key != "" {
		layout = regexp.MustCompile(`\{"id": "Lights".*\}`).ReplaceAll(layout, []byte(key))
	}
	cfg, err := config.Parse(layout, mods)
	must(err)
	m, err := textwidth.New()
	must(err)
	r.ras, err = raster.New()
	must(err)
	net := playertest.NewNet(r.clk, 3, playertest.Faults{Loss: 0.1, Repeat: 0.1, Delay: 2 * time.Millisecond, Jitter: 5 * time.Millisecond})
	r.sofa = &shown{Player: player.New(render.Renderer{M: m, Layout: cfg.Theme}, r.ras, secure.New(playertest.Cable(net.Tally(), "the cable"), &playertest.Memory{}, r.clk, r.log), r.clk, func(in player.Input) {
		switch in.(type) {
		case link.Connected:
			in = engine.PlayerConnected{}
		case link.Lost:
			in = engine.PlayerLost{}
		case player.Found:
			in = engine.PlayerFound{}
		}
		r.eng.FeedPlayer("sofa", in)
	}, r.log)}
	tape := &testkit.Tape{}
	r.deck = &deckTape{Surface: testkit.NewSurface(tape), keys: map[int]view.Key{}}
	r.eng = engine.New(cfg, engine.Deps{Surface: r.deck, Players: map[string]engine.Player{"sofa": r.sofa},
		Modules: mods, Art: testkit.NewArt(tape), Clock: r.clk, Log: r.log})
	r.remote = playertest.New(playertest.NewSecure(net.Player(), r.clk, &playertest.Flash{}, true), r.clk, 1)
	ctx, stop := context.WithCancel(context.Background())
	var running sync.WaitGroup
	r.eng.Start()
	running.Go(func() { r.sofa.Run(ctx) })
	awake, sleep := context.WithCancel(ctx)
	r.sleep = sleep
	running.Go(func() { r.remote.Run(awake) })
	t.Cleanup(func() { r.eng.Stop(); stop(); running.Wait(); _ = r.room.Close() })
	return r
}

func (r *avRoom) log(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, s)
}

func (r *avRoom) logged(want string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.logs, func(l string) bool { return strings.Contains(l, want) })
}

// bubble runs a test in which the clock of the room waits for everybody.
// Without it, a slow computer lets the clock run ahead of the remote, and
// a page comes and goes before the remote has it.
func bubble(f func(t *testing.T)) func(*testing.T) {
	return func(t *testing.T) { synctest.Test(t, f) }
}

// until lets the time go by, 1 ms after the other, until ok. The test runs
// in a bubble.
func (r *avRoom) until(what string, ok func() bool) {
	r.t.Helper()
	for end := r.clk.Now().Add(5 * time.Minute); !ok(); {
		r.clk.Advance(time.Millisecond)
		synctest.Wait()
		if r.clk.Now().After(end) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.t.Fatalf("never: %s; log:\n%s", what, strings.Join(r.logs, "\n"))
		}
	}
}

// pages tells that the remote shows a book of n pages.
func (r *avRoom) pages(n int) func() bool {
	return func() bool { p, _ := r.remote.Shown(); return len(p) == n && r.remote.Keys() != nil }
}

// push presses and releases a key of the deck.
func (r *avRoom) push(i int) {
	r.eng.Feed(input.Event{Kind: input.KeyDown, Index: i})
	r.eng.Feed(input.Event{Kind: input.KeyUp, Index: i})
	r.eng.Settle()
}

// A touch on the remote switches the simulated room to the PC, and the
// remote shows that it is live. Then the trackpad moves the pointer, and a
// press of Power turns the room off.
func TestARemoteInTheRoom(t *testing.T) { bubble(aRemoteInTheRoom)(t) }

func aRemoteInTheRoom(t *testing.T) {
	r := newAVRoom(t, "BD")
	picture := func() []byte {
		t.Helper()
		img, err := r.remote.Draw(r.ras, 0, 120, false)
		if err != nil {
			t.Fatal(err)
		}
		return img.Pix
	}
	r.until("the sources", r.pages(1))
	r.until("the PC is ready", func() bool { return r.sofa.sub(pcItem) == view.ReadyWord })
	before := picture()
	power := wire.Key{Code: 116, Flags: wire.KeyShort, Hold: 25, Protocol: wire.IRSky, Frames: 5, Signal: 0x81A0C}
	if keys := r.remote.Keys(); !slices.Contains(keys, power) {
		t.Errorf("keys %+v, want Power with the signal of Sky for a tally that does not answer", keys)
	}

	r.remote.Touch(wire.Tap, pcItem+1)
	r.until("the PC is live in the room", func() bool { return r.logged("denon: input AUX2") && r.sofa.sub(pcItem) == view.LiveWord })
	r.until("the pages of the PC", r.pages(2))
	if bytes.Equal(picture(), before) {
		t.Error("the remote draws the old state of the PC")
	}

	// The sound mode alone would not fill a page, so it is below the three apps.
	r.remote.Open(1)
	r.remote.Touch(wire.Tap, 3)
	r.until("the gamepad", func() bool { p, _ := r.remote.Shown(); return len(p) == 1 && len(p[0].Items) == 12 && p[0].Bar == 0 })
	if slices.ContainsFunc(r.remote.Keys(), func(k wire.Key) bool { return k.Code == 116 && k.Flags != 0 }) {
		t.Error("Power acts in the gamepad")
	}
	r.until("OK", func() bool {
		r.remote.Tilt(wire.Tilt{Right: 250, Keys: 1 << 4}) // the first one is the centre
		return r.logged("hid: gamepad buttons 0x1, arrows 0 0, stick 0/4 0/4, right 0/4 0/4")
	})
	r.until("the stick is right", func() bool {
		r.remote.Tilt(wire.Tilt{Up: 217, Right: 125, Keys: 1})
		return r.logged("hid: gamepad buttons 0x0, arrows -1 0, stick 0/4 0/4, right -4/4 0/4")
	})
	r.remote.Key(wire.KeyPress, 174)
	r.until("the gamepad lets go", func() bool {
		return r.logged("hid: gamepad buttons 0x0, arrows 0 0, stick 0/4 0/4, right 0/4 0/4") && r.pages(2)()
	})

	// The arrows turn with the page of the keyboard that shows, with no touch.
	r.remote.Open(1)
	r.remote.Touch(wire.Tap, 2)
	r.until("the keyboard", func() bool { p, _ := r.remote.Shown(); return len(p) == 4 })
	for _, c := range []struct{ page, code int }{{3, 105}, {0, 103}} {
		r.remote.Open(c.page)
		r.remote.Key(wire.KeyPress, 103)
		r.until(fmt.Sprintf("an arrow on page %d", c.page), func() bool { return r.logged(fmt.Sprintf("hid: key %d,", c.code)) })
	}
	r.remote.Key(wire.KeyPress, 174)
	r.until("the keyboard is closed", r.pages(2))

	r.remote.Open(1)
	r.remote.Touch(wire.Tap, 1)
	r.until("the trackpad", func() bool { p, _ := r.remote.Shown(); return len(p) == 1 && p[0].Name >= 200 })
	r.remote.Point(func(p *wire.Pointer) { p.X = 500 }) // the base
	for range 50 {
		r.clk.Advance(time.Millisecond)
	}
	r.until("the pointer moves", func() bool {
		r.remote.Point(func(p *wire.Pointer) { p.X += 9 })
		return r.logged("hid: move")
	})
	r.remote.Key(wire.KeyPress, 116)
	r.until("all is off", func() bool { return r.logged("denon: standby") && r.sofa.sub(pcItem) == view.ReadyWord })
	r.until("the sources again", func() bool { return r.pages(1)() && r.logged("the app is closed") })
}

// The receiver sleeps with the input of the PC. A press of another source
// turns it on before its input changes, so the PC is live in the room for a
// moment. No surface may show that.
func TestNoSourceIsLiveOnTheWay(t *testing.T) {
	for name, press := range map[string]func(r *avRoom){
		"from the deck":   func(r *avRoom) { r.push(blurayKey) },
		"from the remote": func(r *avRoom) { r.remote.Touch(wire.Tap, blurayItem+1) },
	} {
		t.Run(name, bubble(func(t *testing.T) {
			r := newAVRoom(t, "AUX2")
			r.until("the sources", r.pages(1))
			r.until("the PC is ready", func() bool { return r.sofa.sub(pcItem) == view.ReadyWord && r.deck.sub(pcKey) == view.ReadyWord })
			flash := false
			r.deck.mu.Lock()
			r.deck.drew = func(i int, k view.Key) { flash = flash || i == pcKey && k.Face.Sub == view.LiveWord }
			r.deck.mu.Unlock()
			press(r)
			between := false // the way really goes over the PC
			r.until("the Blu-ray player is live", func() bool {
				r.room.mu.Lock()
				between = between || r.room.denon.on && r.room.denon.input == "AUX2"
				r.room.mu.Unlock()
				r.deck.mu.Lock()
				defer r.deck.mu.Unlock()
				flash = flash || r.sofa.sub(pcItem) == view.LiveWord
				return r.deck.keys[blurayKey].Face.Sub == view.LiveWord && r.sofa.sub(blurayItem) == view.LiveWord
			})
			if !between || flash {
				t.Errorf("on with the input of the PC: %v; the PC showed LIVE: %v", between, flash)
			}
		}))
	}
}

// A key of the deck finds the remote: it buzzes until a person has it, or
// the key is pressed again. A remote that sleeps cannot.
func TestTheDeckFindsTheRemote(t *testing.T) { bubble(theDeckFindsTheRemote)(t) }

func theDeckFindsTheRemote(t *testing.T) {
	r := newAVRoomWith(t, "BD", `{"id": "Lights", "icon": "bulb", "press": {"task": "Find the remote", "do": [{"action": "surface.find", "args": ["sofa"]}]}, "states": {"failed": {"sub": "FAILED"}}}`)
	const key = 7
	buzzed := func(want ...wire.Buzz) func() bool {
		return func() bool { return slices.Equal(r.remote.Buzzes(), want) }
	}
	step := func(want view.StepStatus) func() bool {
		return func() bool {
			p := r.deck.left()
			return p.Kind == view.PanelStrip && p.Strip.Steps[0].Name == "Find the remote" && p.Strip.Steps[0].Status == want
		}
	}
	r.until("the sources", r.pages(1))
	r.push(key)
	r.until("the remote buzzes", buzzed(wire.BuzzFind))
	r.until("the key runs", func() bool { return r.deck.sub(key) == view.RunningWord && step(view.StepRunning)() })
	r.remote.Key(wire.Found, 0)
	r.until("found", step(view.StepDone))
	r.until("the end", func() bool { return r.deck.sub(key) != view.RunningWord && buzzed(wire.BuzzFind, wire.BuzzStop)() })

	r.push(key)
	r.until("the remote buzzes again", buzzed(wire.BuzzFind, wire.BuzzStop, wire.BuzzFind))
	r.push(key)
	r.until("the key stops it", buzzed(wire.BuzzFind, wire.BuzzStop, wire.BuzzFind, wire.BuzzStop))
	r.until("done", step(view.StepDone))

	r.sleep()
	from := r.clk.Now()
	r.until("the remote is silent", func() bool { return r.clk.Now().Sub(from) > link.Silence+time.Second })
	r.push(key)
	r.until("it fails", step(view.StepFailed))
	if !r.logged(engine.NoLink) {
		t.Error("the log does not tell why")
	}
}

// The press of a source on the remote opens the page "Progress", and its end
// shows the sources again. A person that swipes away in the meantime stays
// on that page.
func TestTheRemoteShowsTheWork(t *testing.T) { bubble(theRemoteShowsTheWork)(t) }

func theRemoteShowsTheWork(t *testing.T) {
	r := newAVRoom(t, "AUX2")
	at := func() string {
		pages, open := r.remote.Shown()
		if open >= len(pages) {
			return ""
		}
		return map[byte]string{1: "sources", 199: "progress"}[pages[open].Name]
	}
	r.until("the sources", r.pages(1))
	r.remote.Touch(wire.Tap, blurayItem+1)
	r.until("the progress", func() bool { return at() == "progress" })
	r.until("the Blu-ray player is live", func() bool { return r.sofa.sub(blurayItem) == view.LiveWord })
	r.until("the sources again", func() bool { return at() == "sources" })
	r.until("the end", func() bool { return r.deck.left().Kind != view.PanelStrip })

	r.remote.Touch(wire.Tap, pcItem+1)
	r.until("the progress", func() bool { return at() == "progress" })
	r.remote.Open(0)
	r.until("the end", func() bool {
		if s := at(); s != "sources" {
			t.Fatalf("the remote goes to %q", s)
		}
		return r.sofa.sub(pcItem) == view.LiveWord && r.deck.left().Kind != view.PanelStrip
	})
}

// The deck shows the steps of each press that has more than one, whichever
// surface it came from and whatever the strip showed.
func TestTheDeckShowsTheWork(t *testing.T) {
	work := func(r *avRoom, title string) func() bool {
		return func() bool {
			p := r.deck.left()
			return p.Kind == view.PanelStrip && p.Strip.Title == title
		}
	}
	turn := func(i int) input.Event { return input.Event{Kind: input.DialTurn, Index: i, Ticks: 1} }
	for _, c := range []struct {
		name   string
		before func(r *avRoom)
		press  func(r *avRoom)
	}{
		{"on the deck", nil, nil},
		{"on the remote", nil, func(r *avRoom) { r.remote.Touch(wire.Tap, blurayItem+1) }},
		{"with the list of the inputs open", func(r *avRoom) { r.eng.Feed(turn(2)) }, nil},
		{"with a dial down", func(r *avRoom) { r.eng.Feed(input.Event{Kind: input.DialDown, Index: 1}) }, nil},
		{"right after another press", func(r *avRoom) { r.push(pcKey); r.until("the PC", work(r, "PC")) }, nil},
		{"of a source that is live already", func(r *avRoom) {
			r.push(blurayKey)
			r.until("the Blu-ray player is live", func() bool { return r.deck.sub(blurayKey) == view.LiveWord })
			r.until("the end of the steps", func() bool { return r.deck.left().Kind != view.PanelStrip })
		}, nil},
	} {
		t.Run(c.name, bubble(func(t *testing.T) {
			r := newAVRoom(t, "AUX2")
			r.until("the sources", r.pages(1))
			r.until("the state of the room", func() bool { return r.deck.sub(pcKey) == view.ReadyWord })
			if c.before != nil {
				c.before(r)
			}
			if c.press == nil {
				r.push(blurayKey)
			} else {
				c.press(r)
			}
			r.until("the steps", work(r, "Blu-ray"))
			from := r.clk.Now()
			r.until("the end", func() bool { return r.deck.left().Kind != view.PanelStrip })
			t.Log(c.name, "shows for", r.clk.Now().Sub(from))
		}))
	}
}
