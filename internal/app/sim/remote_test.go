package sim

import (
	"bytes"
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/engine"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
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

// The AV deck of examples/avdeck with a remote on a net that loses,
// repeats and delays frames: a touch on the remote switches the simulated
// room to the PC, and the remote shows that it is live. Then the trackpad
// moves the pointer, and a hold of Power turns the room off.
func TestARemoteInTheRoom(t *testing.T) {
	const pc = 4 // its place on the page of the sources
	clk := clock.NewFake(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	var mu sync.Mutex
	var logs []string
	logf := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		logs = append(logs, s)
	}
	logged := func(want string) bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.ContainsFunc(logs, func(l string) bool { return strings.Contains(l, want) })
	}
	room := New(Options{Clock: clk, Timings: testTimings(), Log: logf})
	defer func() { _ = room.Close() }()
	room.denon.input = "BD"
	d := room.Drivers()
	mods, err := module.NewRegistry(command.New(command.Options{}),
		denon.New(denon.Options{Dial: func(string, int, func(string)) denon.Conn { return dialDirect(room) }}),
		cec.New(d.CEC), ir.New(d.IR), hid.New(hid.LogOnly()))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load("../../../examples/avdeck/layout.json", mods)
	if err != nil {
		t.Fatal(err)
	}
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	ras, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	net := playertest.NewNet(clk, 3, playertest.Faults{Loss: 0.1, Repeat: 0.1, Delay: 2 * time.Millisecond, Jitter: 5 * time.Millisecond})
	var eng *engine.Engine
	sofa := &shown{Player: player.New(render.Renderer{M: m, Layout: cfg.Theme}, ras, net.Tally(), clk, func(in player.Input) {
		switch in := in.(type) {
		case link.Connected:
			eng.FeedPlayer("sofa", engine.PlayerConnected{})
		case link.Pointer:
			eng.FeedPlayer("sofa", module.Pointer{X: in.X, Y: in.Y})
		case player.Touch:
			eng.FeedPlayer("sofa", module.Touch{Page: in.Page, Item: in.Item, Hold: in.Hold})
		case player.Key:
			if in.Kind == wire.KeyHold {
				eng.FeedPlayer("sofa", module.Key{Code: in.Code, Kind: module.KeyHold})
			}
		}
	}, logf)}
	tape := &testkit.Tape{}
	eng = engine.New(cfg, engine.Deps{Surface: testkit.NewSurface(tape), Players: map[string]engine.Player{"sofa": sofa},
		Modules: mods, Art: testkit.NewArt(tape), Clock: clk, Log: logf})
	remote := playertest.New(net.Player(), clk, 1)
	ctx, stop := context.WithCancel(context.Background())
	var running sync.WaitGroup
	eng.Start()
	running.Go(func() { sofa.Run(ctx) })
	running.Go(func() { remote.Run(ctx) })
	defer func() { eng.Stop(); stop(); running.Wait() }()

	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); !ok(); runtime.Gosched() {
			clk.Advance(time.Millisecond)
			eng.Settle()
			if time.Now().After(end) {
				t.Fatalf("never: %s; log:\n%s", what, strings.Join(logs, "\n"))
			}
		}
	}
	pages := func(n int) func() bool {
		return func() bool { p, _ := remote.Shown(); return len(p) == n && remote.Keys() != nil }
	}
	picture := func() []byte {
		t.Helper()
		img, err := remote.Draw(ras, 0, 120, false)
		if err != nil {
			t.Fatal(err)
		}
		return img.Pix
	}
	until("the sources", pages(1))
	until("the PC is ready", func() bool { return sofa.sub(pc) == "READY" })
	before := picture()

	remote.Touch(wire.Tap, pc+1)
	until("the PC is live in the room", func() bool { return logged("denon: input AUX2") && sofa.sub(pc) == "LIVE" })
	until("the page of the PC", pages(2))
	if bytes.Equal(picture(), before) {
		t.Error("the remote draws the old state of the PC")
	}

	remote.Open(1)
	remote.Touch(wire.Tap, 1)
	until("the trackpad", func() bool { p, _ := remote.Shown(); return len(p) == 1 && p[0].Name >= 200 })
	remote.Point(func(p *wire.Pointer) { p.X = 500 }) // the base
	for range 50 {
		clk.Advance(time.Millisecond)
	}
	until("the pointer moves", func() bool {
		remote.Point(func(p *wire.Pointer) { p.X += 9 })
		return logged("hid: move")
	})
	remote.Key(wire.KeyHold, 116)
	until("all is off", func() bool { return logged("denon: standby") && sofa.sub(pc) == "READY" })
	until("the sources again", func() bool { return pages(1)() && logged("the app is closed") })
}
