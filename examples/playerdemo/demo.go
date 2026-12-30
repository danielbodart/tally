package main

import (
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The hard keys that the demo uses, as Linux key codes.
const (
	keyPower, keyUp, keyDown, keyLeft, keyRight = 116, 103, 108, 105, 106
	keyOK, keyBack, keyExit, keyPlay            = 352, 412, 174, 207
	keyVolumeUp, keyVolumeDown                  = 115, 114
)

// otherKeys only write a line in the log.
var otherKeys = []uint16{keyUp, keyDown, keyLeft, keyRight, keyOK, keyBack, keyExit, keyPlay, 113, 402, 403, 139, 358, 395,
	364, 102, 119, 128, 167, 168, 159, 398, 399, 400, 401, 389}

// warmFor is how long a source warms before it is live.
const warmFor = 3 * time.Second

// source is a key of the sources page, from examples/avdeck/layout.json.
type source struct {
	name, icon, color string
	off               string // the state word while it is not live
	stays             bool   // it stays on when another source is live
}

const (
	allOff = 3
	pc     = 5
	lights = 7
)

var sources = [8]source{
	{"Sky", "sky", "#0A84FF", "ASLEEP", true}, {"Google TV", "google", "", "ASLEEP", true}, {"Blu-ray", "dvd", "", "ASLEEP", true},
	{name: "All off", icon: "power"},
	{"Switch", "nintendo-switch", "#E60012", "ASLEEP", true}, {"PC", "steam", "#C7D5E0", "READY", false},
	{"PlayStation", "playstation", "#0070D1", "OFF", false}, {name: "Lights", icon: "bulb"},
}

var sounds = []string{"Movie", "Music", "Stereo", "Game", "Direct"}

// The icons of the two pages of the PC, on the 24-unit grid.
var (
	trackpadIcon = theme.Icon{D: "M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z M3 15h18 M12 15v5"}
	keyboardIcon = theme.Icon{D: "M4 6h16a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z M6 10h.01 M10 10h.01 M14 10h.01 M18 10h.01 M8 14h8"}
)

// The names of the pages. The page of source i is pageSource + i.
const (
	pageSources byte = iota + 1
	pageTrackpad
	pageKeyboard
	pageSource
)

// The items of the page of a source.
const (
	itemSound byte = iota + 1
	itemTrackpad
	itemKeyboard
)

const none = -1

// demo is the state of the room, on the screen only. One goroutine uses it.
type demo struct {
	pc     hid.Target
	clk    clock.Clock
	screen func(view.Book)
	logf   func(string, ...any)
	due    chan func() // work of a timer, for the goroutine of the demo

	live, warming int // an index in sources, or none
	warmTimer     clock.Timer
	on            [len(sources)]bool
	sound         int
	app           module.Session // the trackpad or the keyboard, or nil
	appPage       byte           // pageTrackpad or pageKeyboard
	appBook       view.Book
	turn          byte
	open          int
}

func newDemo(c hid.Target, clk clock.Clock, show func(view.Book), logf func(string, ...any)) *demo {
	return &demo{pc: c, clk: clk, screen: show, logf: logf, due: make(chan func(), 8), live: none, warming: none}
}

func (d *demo) show() { d.screen(d.book()) }

// goTo makes the player open a page.
func (d *demo) goTo(open int) {
	d.turn++
	d.open = open
}

func (d *demo) input(i player.Input) {
	d.logf("%T %+v", i, i)
	switch i := i.(type) {
	case link.Connected, link.Lost:
		d.closeApp()
	case link.Pointer:
		d.toApp(module.Pointer{X: i.X, Y: i.Y, Wheel: i.Wheel, Taps: i.Taps, Holds: i.Holds, Buttons: i.Buttons})
	case player.Key:
		d.key(i)
	case player.Touch:
		d.touch(i)
	}
	d.show()
}

func (d *demo) touch(t player.Touch) {
	switch {
	case d.app != nil:
		if t.Page == d.appPage {
			d.toApp(module.Touch{Page: 1, Item: t.Item, Hold: t.Hold})
		}
	case t.Page == pageSources:
		d.pick(int(t.Item)-1, t.Hold)
	case t.Item == itemSound:
		d.sound = (d.sound + 1) % len(sounds)
	case t.Item == itemTrackpad:
		d.openApp(pageTrackpad, hid.OpenTrackpad)
	case t.Item == itemKeyboard:
		d.openApp(pageKeyboard, hid.OpenKeyboard)
	}
}

// pick does a touch of a key of the sources page.
func (d *demo) pick(i int, hold bool) {
	switch {
	case i == allOff && hold:
		d.cancelWarm()
		d.live = none
		clear(d.on[:])
	case i < 0 || i >= len(sources) || i == allOff || i == lights || i == d.live || i == d.warming:
	default:
		d.cancelWarm()
		d.warming = i
		var t clock.Timer
		t = d.clk.AfterFunc(warmFor, func() {
			d.due <- func() {
				if d.warmTimer != t {
					return // a newer touch
				}
				d.warmTimer, d.live, d.warming = nil, i, none
				d.on[i] = sources[i].stays
				d.closeApp()
				d.goTo(1)
				d.show()
			}
		})
		d.warmTimer = t
	}
}

func (d *demo) cancelWarm() {
	if d.warmTimer != nil {
		d.warmTimer.Stop()
		d.warmTimer = nil
	}
	d.warming = none
}

// openApp opens the trackpad or the keyboard of the PC.
func (d *demo) openApp(page byte, open func(hid.Target, func(view.Book)) module.Session) {
	d.appPage = page
	d.app = open(d.pc, func(b view.Book) { d.appBook = b })
	d.goTo(0)
}

func (d *demo) closeApp() {
	if d.app != nil {
		d.app.Close()
		d.app = nil
		d.goTo(1)
	}
}

func (d *demo) toApp(in any) {
	if d.app != nil && !d.app.Input(in) {
		d.closeApp()
	}
}

var kinds = map[wire.Kind]module.KeyKind{wire.KeyPress: module.KeyPress, wire.KeyHold: module.KeyHold,
	wire.KeyRepeat: module.KeyRepeat, wire.KeyRelease: module.KeyRelease}

func (d *demo) key(k player.Key) {
	if k.Code == keyExit {
		d.closeApp()
		return
	}
	d.toApp(module.Key{Code: k.Code, Kind: kinds[k.Kind]})
}

func (d *demo) book() view.Book {
	b := view.Book{Turn: d.turn, Open: d.open}
	if d.app != nil {
		page := d.appBook.Pages[0]
		page.Name = d.appPage
		b.Pages = []view.Page{page}
		b.Keys = append([]view.HardKey{{Code: keyExit, Short: true}}, d.appBook.Keys...)
		return b
	}
	b.Pages = []view.Page{d.sourcesPage()}
	if d.live != none {
		b.Pages = append(b.Pages, d.livePage())
	} else {
		b.Open = 0
	}
	b.Keys = append(b.Keys, view.HardKey{Code: keyPower, Long: true},
		view.HardKey{Code: keyVolumeUp, Short: true, Repeats: true}, view.HardKey{Code: keyVolumeDown, Short: true, Repeats: true})
	for _, c := range otherKeys {
		b.Keys = append(b.Keys, view.HardKey{Code: c, Short: true})
	}
	return b
}

// place gives item n of a page with two items across.
func place(n int, id byte, f view.Face) view.Item {
	return view.Item{ID: id, X: n % 2 * 120, Y: n / 2 * 120, W: 120, H: 120, Face: f}
}

func (d *demo) sourcesPage() view.Page {
	p := view.Page{Name: pageSources, Title: "Sources"}
	for i, s := range sources {
		icon, _ := theme.IconOf(s.icon)
		f := view.Face{Icon: &icon, Sub: s.off, Tone: "dim"}
		switch {
		case i == allOff:
			f.Sub = "OFF"
			if d.live != none || d.warming != none || d.on != [len(sources)]bool{} {
				f.Sub, f.Tone = "ON", "idle"
			}
		case i == lights:
			f.Sub = "OFFLINE"
		case i == d.warming:
			f.Sub, f.Tone = "WARMING", "pending"
		case i == d.live:
			f.Sub, f.Tone, f.IconColor = "LIVE", "active", s.color
		case d.on[i]:
			f.Sub, f.Tone = "ON", "idle"
		}
		item := place(i, byte(i+1), f)
		item.Waiting, item.Hold = i == d.warming, i == allOff
		p.Items = append(p.Items, item)
	}
	return p
}

func (d *demo) livePage() view.Page {
	p := view.Page{Name: pageSource + byte(d.live), Title: sources[d.live].name}
	if d.live == pc {
		p.Items = append(p.Items, place(0, itemTrackpad, view.Face{Icon: &trackpadIcon, Sub: "TRACKPAD", Tone: "idle"}),
			place(1, itemKeyboard, view.Face{Icon: &keyboardIcon, Sub: "KEYBOARD", Tone: "idle"}))
	}
	p.Items = append(p.Items, place(len(p.Items), itemSound, view.Face{Label: sounds[d.sound], Sub: "SOUND", Tone: "idle"}))
	return p
}
