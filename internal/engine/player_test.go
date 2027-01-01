package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// playerConfig is a room with two sources, tv and pc, that are live in the
// state of their name of the source "display".
const playerConfig = `{"sleep": {"source": "display", "state": "off"},
"theme": {"strip": {"progress": true}},
"keys": [
	{"id": "TV", "status": {"source": "display"}, "press": ["watch", "tv"],
		"states": {"tv": {"sub": "LIVE"}, "warm": {"sub": "WARM", "tone": "running"}, "default": {"sub": "ON"}}},
	{"id": "PC", "press": ["watch", "pc"]},
	{"id": "All-off", "longPress": ["off"]},
	{"id": "Bad", "press": ["bad"], "states": {"failed": {"sub": "NO"}}}],
"strip": {"sources": {
	"tv": {"label": "The TV", "when": {"source": "display", "state": "tv"}, "controls": [{"name": "Nav", "navigation": {
		"up": ["key", "up"], "down": ["key", "down"], "left": ["key", "left"], "right": ["key", "right"], "ok": ["key", "ok"], "back": ["key", "back"]}}]},
	"pc": {"label": "PC", "when": {"source": "display", "state": "pc"}, "controls": [{"name": "Main", "blocks": [{"label": "A", "press": ["a"]}]}]},
	"idle": {"controls": [{"name": "Main", "blocks": [{"kind": "text", "text": "Nothing"}]}]}}},
"surfaces": {"sofa": {"kind": "harmony", "home": ["TV", "PC", "Bad"],
	"hard": {"power": {"press": {"key": "All-off"}}, "volumeUp": {"press": ["louder"], "repeat": true},
		"info": {"press": ["info"]}, "ok": {"press": ["enter"]}, "exit": {"press": ["exit"]}},
	"sources": {
		"tv": {"navigation": true, "hard": {"rewind": {"press": ["previous"], "hold": ["rewind"]}, "stop": {"press": ["bad"]},
				"back": {"signal": {"device": "sky", "code": "back"}}},
			"items": [{"kind": "cycle", "label": "Sound", "status": ["sound"], "values": [{"value": "A", "label": "Film"}, "B"], "press": ["set", "{value}"]},
				{"label": "Broken", "press": ["bad"]}]},
		"pc": {"items": [{"app": "x.pad", "label": "Pad"}, {"app": "x.none", "label": "None"}, {"app": "x.shut", "label": "Shut"}]}}}}}`

// fakeRemote keeps what the engine gives a player.
type fakeRemote struct {
	mu     sync.Mutex
	book   view.Book
	books  int
	fails  int
	finds  []bool
	sticks []module.Sticks
	// layouts are the calls of SetLayout.
	layouts []theme.Layout
}

func (p *fakeRemote) Show(b view.Book) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.book = b
	p.books++
}

func (p *fakeRemote) SetLayout(l theme.Layout) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.layouts = append(p.layouts, l)
}

func (p *fakeRemote) Find(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.finds = append(p.finds, on)
}

func (p *fakeRemote) Sticks(s module.Sticks) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sticks = append(p.sticks, s)
}

func (p *fakeRemote) Buzz(int) {}

func (p *fakeRemote) Fail() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fails++
}

// padModule gives the app x.pad, which shows a pad and writes its input,
// and the app x.shut, which does not open. It has the infrared code of Back.
type padModule struct{ did *[]string }

func (padModule) Name() string { return "x" }
func (padModule) Section() module.Section {
	return module.Section{Key: "x", Signal: func(any, string, string) (module.Signal, error) {
		return module.Signal{Protocol: "rc6-6-28", Value: "0x0081683", Frames: 3}, nil
	}}
}
func (padModule) Mount(module.Host, any) (stop func()) { return nil }
func (m padModule) add(format string, a ...any)        { *m.did = append(*m.did, fmt.Sprintf(format, a...)) }
func (m padModule) Close()                             { m.add("close") }
func (m padModule) Input(in any) bool {
	m.add("%+v", in)
	k, ok := in.(module.Key)
	return !ok || k.Code != core.KeyBack
}

func (m padModule) Provides() module.Provides {
	return module.Provides{Apps: []module.App{
		{Name: "x.pad", Needs: core.Caps{Touch: true}, Open: func(_ module.Host, show func(view.Book)) (module.Session, error) {
			show(view.Book{Pages: []view.Page{{Name: 1, Title: "Pad", Pad: true}}, Keys: []view.HardKey{{Code: core.KeyBack, Short: true}, {Code: core.KeyOK}}})
			m.add("open")
			return m, nil
		}},
		{Name: "x.shut", Open: func(module.Host, func(view.Book)) (module.Session, error) { return nil, errors.New("it is shut") }},
	}}
}

// playerRig is a rig with the surface "sofa".
type playerRig struct {
	*rig
	t    *testing.T
	out  *fakeRemote
	apps []string // what the apps did
}

func newPlayerRig(t *testing.T, cfg string, opts ...func(*rigSetup)) *playerRig {
	t.Helper()
	p := &playerRig{t: t, out: &fakeRemote{}}
	screen := &fakeScreen{}
	setup := func(d *rigSetup) {
		mods, err := module.NewRegistry(command.New(command.Options{Run: func(argv []string) command.Output { return p.run(argv) }}),
			screenModule{screen}, padModule{&p.apps})
		if err != nil {
			t.Fatal(err)
		}
		d.Modules, d.Players = mods, map[string]Player{"sofa": p.out}
	}
	// "x.none" is no app: only a wiring with no apps lets it pass.
	cfg = strings.Replace(cfg, `{"app": "x.none", "label": "None"}, `, "", 1)
	p.rig = newRig(t, cfg, map[string]func([]string) command.Output{"*": out(""), "sound": out("A"),
		"bad": func([]string) command.Output { return command.Output{Code: 1, Stderr: "it is bad"} }}, append([]func(*rigSetup){setup}, opts...)...)
	p.screen = screen
	p.e.Start()
	p.settle()
	p.at("idle")
	return p
}

// at sets the state of the room.
func (p *playerRig) at(state string) {
	p.screen.set(state)
	p.settle()
}

func (p *playerRig) feed(evs ...any) {
	for _, ev := range evs {
		p.e.FeedPlayer("sofa", ev)
		p.settle()
	}
}

func (p *playerRig) book() view.Book {
	p.out.mu.Lock()
	defer p.out.mu.Unlock()
	return p.out.book
}

// touch touches an item of the open book by its place.
func (p *playerRig) touch(page, item int, hold bool) {
	pg := p.book().Pages[page]
	p.feed(module.Touch{Page: pg.Name, Item: pg.Items[item].ID, Hold: hold})
}

func (p *playerRig) key(name string, kinds ...module.KeyKind) {
	i := slices.IndexFunc(core.HardKeys, func(k core.HardKey) bool { return k.Name == name })
	for _, k := range kinds {
		p.feed(module.Key{Code: core.HardKeys[i].Code, Kind: k})
	}
}

// ran gives the commands since the last call, without the statuses.
func (p *playerRig) ran(want ...string) {
	p.t.Helper()
	p.r.mu.Lock()
	got := slices.DeleteFunc(p.r.calls, func(c string) bool { return c == "sound" })
	p.r.calls = nil
	p.r.mu.Unlock()
	if !slices.Equal(got, want) {
		p.t.Errorf("ran %q, want %q", got, want)
	}
}

func (p *playerRig) titles() []string {
	var out []string
	for _, pg := range p.book().Pages {
		out = append(out, pg.Title)
	}
	return out
}

func (p *playerRig) hard(code uint16) *view.HardKey {
	for _, k := range p.book().Keys {
		if k.Code == code {
			return &k
		}
	}
	return nil
}

func TestPlayerFollowsTheLiveSource(t *testing.T) {
	p := newPlayerRig(t, playerConfig)
	b := p.book()
	if len(b.Pages) != 1 || b.Pages[0].Title != "Sources" || len(b.Pages[0].Items) != 3 || b.Turn != 0 || b.Open != 0 {
		t.Fatalf("nothing live: %+v", b)
	}
	for i, want := range [][3]int{{0, 0, 120}, {120, 0, 120}, {0, 120, 240}} { // the last one is alone in its row
		if it := b.Pages[0].Items[i]; it.X != want[0] || it.Y != want[1] || it.W != want[2] || it.H != 120 || it.ID != byte(i+1) {
			t.Errorf("item %d: %+v", i, it)
		}
	}
	if p.hard(core.KeyUp) != nil || !p.hard(116).Short || p.hard(116).Long || !p.hard(115).Repeats {
		t.Errorf("hard keys %+v", b.Keys)
	}
	p.at("tv")
	b = p.book()
	if want := []string{"Sources", "The TV"}; !slices.Equal(p.titles(), want) || b.Turn != 0 || b.Open != 0 {
		t.Fatalf("tv is live: %q, %+v", p.titles(), b)
	}
	if f := b.Pages[0].Items[0].Face; f.Sub != "LIVE" {
		t.Errorf("the key of the source %+v", f)
	}
	if f := b.Pages[1].Items[0].Face; f.Label != "Film" || f.Sub != "SOUND" {
		t.Errorf("the cycle %+v", f)
	}
	if k := p.hard(core.KeyBack); k == nil || !k.Short || k.Repeats || k.Signal.Code != 0x81683 {
		t.Errorf("Back %+v", k)
	}
	if k := p.hard(168); k == nil || !k.Short || !k.Long {
		t.Errorf("Rewind %+v", k)
	}
	name := b.Pages[1].Name
	p.at("pc")
	if b = p.book(); !slices.Equal(p.titles(), []string{"Sources", "PC"}) || b.Pages[1].Name == name || b.Turn != 0 {
		t.Errorf("pc is live: %+v", b)
	}
	p.at("warm")
	if it := p.book().Pages[0].Items[0]; !it.Running || p.book().Pages[0].Items[1].Running {
		t.Errorf("a source that warms: %+v", it)
	}
}

func TestPlayerTapAndHold(t *testing.T) {
	p := newPlayerRig(t, strings.Replace(playerConfig, `"home": ["TV", "PC", "Bad"]`, `"home": ["TV", "PC", "Bad", "All-off"]`, 1))
	p.at("tv")
	p.ran()
	p.touch(0, 1, false)
	p.touch(0, 1, true) // it has no long press
	p.ran("watch pc")
	if items := p.book().Pages[0].Items; items[1].Hold || !items[3].Hold {
		t.Errorf("holds %+v", items)
	}
	p.touch(0, 3, false) // it has only a long press
	p.touch(0, 3, true)
	p.ran("off")
	p.touch(1, 0, false)
	p.ran("set B")

	// A failed key has its failure state, and the next touch clears it.
	p.touch(0, 2, false)
	if f := p.book().Pages[0].Items[2].Face; !f.Warn || f.Reason != "NO" {
		t.Errorf("a failed key %+v", f)
	}
	p.touch(1, 1, false)
	if f := p.book().Pages[0].Items[2].Face; f.Warn {
		t.Errorf("after the next touch %+v", f)
	}
	if f := p.book().Pages[1].Items[1].Face; !f.Warn {
		t.Errorf("a failed button %+v", f)
	}
	p.advance(WarnFor * time.Millisecond)
	if f := p.book().Pages[1].Items[1].Face; f.Warn {
		t.Errorf("a failed button later %+v", f)
	}
	if p.out.fails != 0 {
		t.Errorf("a touch made %d buzzes", p.out.fails)
	}
	if l := p.logs.all(); !slices.Contains(l, "sofa Broken: bad exited 1: it is bad") {
		t.Errorf("log %q", l)
	}
}

// A touch that was on its way when its page went away does nothing.
func TestPlayerLateTouch(t *testing.T) {
	p := newPlayerRig(t, playerConfig)
	p.at("tv")
	tv := p.book().Pages[1].Name
	p.at("pc")
	p.ran()
	p.feed(module.Touch{Page: tv, Item: 1}, module.Touch{Page: 1, Item: 0}, module.Touch{Page: 1, Item: 9}, module.Touch{Page: appPage, Item: 1})
	p.ran()
	if l := p.logs.all(); l[len(l)-1] != "sofa: dropped a touch on a page that is gone" {
		t.Errorf("log %q", l)
	}
}

func TestPlayerHardKeys(t *testing.T) {
	p := newPlayerRig(t, playerConfig)
	p.key("ok", module.KeyPress)
	p.key("up", module.KeyPress)
	p.ran("enter") // Up has no use now
	p.at("tv")
	p.key("ok", module.KeyPress)
	p.key("back", module.KeyPress)
	p.key("info", module.KeyPress)
	p.key("rewind", module.KeyPress)
	p.key("rewind", module.KeyHold)
	p.key("power", module.KeyPress)
	p.key("power", module.KeyHold) // it has no hold
	p.ran("key ok", "key back", "info", "previous", "rewind", "off")
	if p.out.fails != 0 {
		t.Errorf("%d buzzes", p.out.fails)
	}
	p.key("stop", module.KeyPress)
	p.ran("bad")
	if p.out.fails != 1 {
		t.Errorf("%d buzzes of a failed key, want 1", p.out.fails)
	}
}

// The steps go at the rate of the navigation, and stop with the key.
func TestPlayerRepeats(t *testing.T) {
	p := newPlayerRig(t, playerConfig)
	p.at("tv")
	p.ran()
	p.key("up", module.KeyPress)
	for range 10 { // a second
		p.advance(100 * time.Millisecond)
		p.key("up", module.KeyRepeat)
	}
	p.ran("key up", "key up", "key up", "key up", "key up")
	p.key("up", module.KeyRepeat, module.KeyRelease)
	p.advance(time.Second)
	p.ran()

	// Quick presses all count.
	p.key("down", module.KeyPress, module.KeyRelease, module.KeyPress, module.KeyRelease)
	p.advance(249 * time.Millisecond)
	p.ran("key down")
	p.advance(time.Millisecond)
	p.ran("key down")

	// A repeat does nothing while the press before it runs.
	block := make(chan struct{})
	p.r.answers["louder"] = func([]string) command.Output { p.r.hold(block); return command.Output{} }
	for _, k := range []module.KeyKind{module.KeyPress, module.KeyRepeat, module.KeyRepeat} {
		p.key("volumeUp", k)
	}
	p.ran("louder")
	release(p.e, block)
	p.settle()
	p.key("volumeUp", module.KeyRepeat)
	p.ran("louder")
	release(p.e, block)
	p.settle()
}

func TestPlayerApp(t *testing.T) {
	p := newPlayerRig(t, playerConfig)
	p.at("pc")
	did := func(want ...string) {
		t.Helper()
		if !slices.Equal(p.apps, want) {
			t.Errorf("the app did %q, want %q", p.apps, want)
		}
		p.apps = nil
	}
	open := func() {
		t.Helper()
		turn := p.book().Turn
		p.touch(1, 0, false)
		b := p.book()
		if len(b.Pages) != 1 || !b.Pages[0].Pad || b.Pages[0].Name != appPage || b.Turn != turn+1 || b.Open != 0 {
			t.Fatalf("the open app %+v", b)
		}
		did("open")
	}
	closed := func(want int) {
		t.Helper()
		if b := p.book(); len(b.Pages) < 1 || b.Pages[0].Title != "Sources" || b.Open != want {
			t.Fatalf("the closed app %+v", b)
		}
	}
	open()
	// The app takes OK, with no function; Info stays with the surface.
	if k := p.hard(core.KeyOK); k == nil || *k != (view.HardKey{Code: core.KeyOK}) || p.hard(core.KeyBack) == nil || p.hard(core.KeyExit) == nil || p.hard(358) == nil {
		t.Errorf("hard keys %+v", p.book().Keys)
	}
	p.ran()
	p.feed(module.Pointer{X: 3}, module.Touch{Page: 1, Item: 1}, module.Touch{Page: appPage, Item: 7})
	did("{X:3 Y:0 Wheel:0 Pan:0 Taps:0 Holds:0 Buttons:0}", "{Page:1 Item:7 Hold:false}")
	p.key("volumeUp", module.KeyPress)
	p.feed(module.Key{Code: core.KeyOK, Kind: module.KeyPress, Page: appPage})
	p.ran("louder")
	turn := p.book().Turn
	p.key("exit", module.KeyPress)
	did("{Code:352 Kind:1 Page:1}", "close")
	closed(1)
	if p.book().Turn != turn+1 {
		t.Error("the end of the app does not turn the page")
	}
	p.key("exit", module.KeyPress)
	p.ran("exit")
	p.feed(module.Pointer{X: 3})
	did()

	open()
	p.key("back", module.KeyPress) // the app ends itself
	did("{Code:412 Kind:1 Page:0}", "close")
	closed(1)
	for _, ev := range []any{PlayerLost{}, PlayerConnected{}} {
		open()
		p.feed(ev)
		did("close")
		closed(1)
	}
	open()
	p.at("tv")
	did("close")
	closed(0)
	p.at("pc")

	p.touch(1, 1, false)
	if f := p.book().Pages[1].Items[1].Face; !f.Warn {
		t.Errorf("an app that does not open %+v", f)
	}
	open()
	p.e.Stop()
	did("close")
}

// A group starts a page only when the page before it is 80% full, and the
// new one also gets that full.
func TestPlayerGroups(t *testing.T) {
	b := `{"label": "B", "press": ["b"]}`
	group := func(n int) string { return "[" + strings.TrimSuffix(strings.Repeat(b+",", n), ",") + "]" }
	for _, c := range []struct {
		groups []int
		want   [][]int // the y of each item of each page
	}{
		{[]int{1, 1}, [][]int{{0, 0}}}, // two groups share a row
		{[]int{1, 1, 1}, [][]int{{0, 0, 120}}},
		{[]int{1, 1, 1, 1}, [][]int{{0, 0, 120, 120}}},
		{[]int{3, 1}, [][]int{{0, 0, 120, 120}}}, // the PC: three apps and the sound mode
		{[]int{4, 1, 4}, [][]int{{0, 0, 120, 120}, {0, 0, 120, 120, 240}}},
		{[]int{6, 1, 4}, [][]int{{0, 0, 120, 120, 240, 240}, {0, 0, 120, 120, 240}}},
		{[]int{3, 5}, [][]int{{0, 0, 120}, {0, 0, 120, 120, 240}}},
		{[]int{2, 6, 1}, [][]int{{0, 0, 120, 120, 240, 240, 360, 360, 480}}},
	} {
		var gs []string
		for _, n := range c.groups {
			gs = append(gs, group(n))
		}
		cfg := strings.Replace(playerConfig, `[{"app": "x.pad", "label": "Pad"}, {"app": "x.none", "label": "None"}, {"app": "x.shut", "label": "Shut"}]`, "["+strings.Join(gs, ",")+"]", 1)
		p := newPlayerRig(t, cfg)
		p.at("pc")
		var got [][]int
		for _, pg := range p.book().Pages[1:] {
			var ys []int
			for n, i := range pg.Items {
				if wide := n == len(pg.Items)-1 && n%2 == 0; (i.W == 240) != wide || i.X != n%2*120 {
					t.Errorf("groups %v, item %d: %+v", c.groups, n, i)
				}
				ys = append(ys, i.Y)
			}
			got = append(got, ys)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("groups %v: %v, want %v", c.groups, got, c.want)
		}
	}
}

// The page scrolls to the key of the live source, and to no other key.
func TestPlayerShowsTheLiveKey(t *testing.T) {
	p := newPlayerRig(t, strings.Replace(playerConfig, `"when": {"source": "display", "state": "tv"}`, `"when": {"source": {"source": "key", "args": ["TV"]}, "state": "tv"}`, 1))
	for _, live := range []bool{true, false} {
		p.at(map[bool]string{true: "tv", false: "warm"}[live])
		for n, i := range p.book().Pages[0].Items {
			if i.InView != (live && n == 0) {
				t.Errorf("live %v, item %d: %+v", live, n, i)
			}
		}
	}
}

// A wiring with no apps leaves the item of an app out.
func TestPlayerWithoutApps(t *testing.T) {
	var g *rig
	out1 := &fakeRemote{}
	cfg := strings.Replace(playerConfig, `"back": {"signal": {"device": "sky", "code": "back"}}`, `"back": {"press": ["x"]}`, 1)
	g = newRig(t, cfg, map[string]func([]string) command.Output{"*": out("")}, func(d *rigSetup) {
		d.Players = map[string]Player{"sofa": out1}
	})
	g.e.Start()
	g.settle()
	g.screen.set("pc")
	g.settle()
	if n := len(out1.book.Pages); n != 1 {
		t.Errorf("%d pages, want no page with no items", n)
	}
	if !slices.Contains(g.logs.all(), "sofa: no module of this tally gives the app x.none") {
		t.Errorf("log %q", g.logs.all())
	}
}

// tape is a surface that writes each call.
type tape struct {
	mu    sync.Mutex
	lines []string
}

func (s *tape) add(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, fmt.Sprintf(format, a...))
}
func (s *tape) DrawKey(i int, k view.Key)     { s.add("key %d %+v", i, k) }
func (s *tape) DrawPanel(i int, p view.Panel) { s.add("panel %d %+v", i, p) }
func (s *tape) DrawStrip(f view.Frame)        { s.add("strip %+v", f) }
func (s *tape) SetLayout(l theme.Layout)      { s.add("layout %+v", l) }
func (s *tape) SetBrightness(p int)           { s.add("brightness %d", p) }
func (s *tape) SetAsleep(a bool)              { s.add("asleep %v", a) }

// The deck draws the same, call by call, with a session on a player and
// without one: the page, the strip, the blink and the sleep of the deck
// know nothing of the player.
func TestPlayerLeavesTheDeckAlone(t *testing.T) {
	play := func(session bool) []string {
		s := &tape{}
		p := newPlayerRig(t, playerConfig, func(d *rigSetup) { d.Surface = s })
		do := func(f func()) {
			if session {
				f()
			}
			p.advance(300 * time.Millisecond)
		}
		do(func() { p.feed(PlayerConnected{}) })
		p.at("tv")
		do(func() {
			p.key("up", module.KeyPress, module.KeyRepeat, module.KeyRelease)
			p.key("stop", module.KeyPress) // it fails
			p.key("rewind", module.KeyHold)
		})
		p.e.Feed(input.Event{Kind: input.DialTurn, Index: 2, Ticks: 1})
		do(func() { p.touch(1, 0, false); p.touch(1, 1, false) })
		p.at("pc")
		do(func() { p.touch(1, 0, false); p.feed(module.Pointer{X: 1}) })
		p.at("off")
		do(func() {
			p.feed(PlayerLost{}, PlayerConnected{})
			p.key("info", module.KeyPress)
			p.key("volumeUp", module.KeyPress, module.KeyRepeat, module.KeyRelease)
		})
		p.at("tv")
		p.advance(time.Minute)
		return s.lines
	}
	with, without := play(true), play(false)
	if len(without) < 10 || !slices.Contains(without, "asleep true") {
		t.Fatalf("the deck did %q", without)
	}
	if !slices.Equal(with, without) {
		for i := range min(len(with), len(without)) {
			if with[i] != without[i] {
				t.Fatalf("call %d:\n%s\nwant\n%s", i, with[i], without[i])
			}
		}
		t.Fatalf("%d calls, want %d", len(with), len(without))
	}
}

// The look that the configuration mode of the deck saves is for the players
// too.
func TestPlayerGetsTheSavedLook(t *testing.T) {
	p := newPlayerRig(t, playerConfig)
	p.chord()
	p.turnDial(2, 1)
	if n := len(p.out.layouts); n != 0 {
		t.Errorf("%d layouts before the save", n)
	}
	p.chord()
	if l := p.out.layouts; len(l) != 1 || l[0] != p.e.look.Theme || l[0] == p.e.cfg.Theme {
		t.Errorf("layouts after the save: %+v", l)
	}
}

// A press that began on the player keeps its display on while it runs. A
// press of the deck does not.
func TestAPressKeepsTheDisplayOn(t *testing.T) {
	p := newPlayerRig(t, workConfig)
	stay := func(when string, want bool) {
		t.Helper()
		if got := p.book().Stay; got != want {
			t.Errorf("%s: the display stays on: %t", when, got)
		}
	}
	pressKey(p.rig, 0)
	stay("a press of the deck", false)
	p.touch(0, 0, false)
	stay("a press of the player", true)
	p.touch(0, 0, false)
	stay("a second press, which stops the first", true)
	pressKey(p.rig, 0)
	stay("the deck stopped it", false)
	p.touch(0, 0, false)
	p.at("tv")
	stay("the end", false)
	p.at("idle")
	p.touch(0, 0, false)
	stay("it runs again", true)
	p.advance(time.Minute)
	stay("a failure", false)
}
