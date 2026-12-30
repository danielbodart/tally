package main

import (
	"time"

	"github.com/danielbodart/tally/clock"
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
	pc     computer
	clk    clock.Clock
	screen func(view.Book)
	logf   func(string, ...any)
	due    chan func() // work of a timer, for the goroutine of the demo

	live, warming int // an index in sources, or none
	warmTimer     clock.Timer
	on            [len(sources)]bool
	sound         int
	app           byte // pageTrackpad, pageKeyboard, or 0
	shift         bool
	buttons       byte // the mouse buttons that are down, as in link.Pointer
	turn          byte
	open          int
}

func newDemo(c computer, clk clock.Clock, show func(view.Book), logf func(string, ...any)) *demo {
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
		d.release()
	case link.Pointer:
		if d.app == pageTrackpad {
			d.point(i)
		}
	case player.Key:
		d.key(i)
	case player.Touch:
		d.touch(i)
	}
	d.show()
}

func (d *demo) touch(t player.Touch) {
	switch {
	case t.Page == pageKeyboard && d.app == pageKeyboard:
		d.typeKey(t.Item)
	case d.app != 0:
	case t.Page == pageSources:
		d.pick(int(t.Item)-1, t.Hold)
	case t.Item == itemSound:
		d.sound = (d.sound + 1) % len(sounds)
	case t.Item == itemTrackpad:
		d.app = pageTrackpad
		d.goTo(0)
	case t.Item == itemKeyboard:
		d.app, d.shift = pageKeyboard, false
		d.goTo(0)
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
				d.app = 0
				d.release()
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

func (d *demo) key(k player.Key) {
	if d.app == 0 {
		return
	}
	if k.Kind == wire.KeyPress && (k.Code == keyExit || k.Code == keyBack && d.app == pageTrackpad) {
		d.release()
		d.app = 0
		d.goTo(1)
		return
	}
	if code, ok := typed[k.Code]; ok && d.app == pageKeyboard && (k.Kind == wire.KeyPress || k.Kind == wire.KeyRepeat) {
		d.pc.Type(code, false)
	}
}

// point moves the pointer. A tap is a left click, a hold a right click.
func (d *demo) point(p link.Pointer) {
	if p.X != 0 || p.Y != 0 || p.Wheel != 0 {
		d.pc.Move(p.X, p.Y, p.Wheel)
	}
	d.press(p.Buttons)
	for button, clicks := range [2]int{p.Taps, p.Holds} {
		for range min(clicks, 3) {
			d.pc.Button(button, true)
			d.pc.Button(button, false)
		}
	}
}

// press gives the mouse buttons that are down now.
func (d *demo) press(buttons byte) {
	for b := range 2 {
		if bit := byte(1) << b; (buttons^d.buttons)&bit != 0 {
			d.pc.Button(b, buttons&bit != 0)
		}
	}
	d.buttons = buttons
}

func (d *demo) release() { d.press(0) }

func (d *demo) book() view.Book {
	b := view.Book{Turn: d.turn, Open: d.open}
	switch d.app {
	case pageTrackpad:
		b.Pages = []view.Page{{Name: pageTrackpad, Title: "Trackpad", Pad: true}}
		// OK and Menu are the mouse buttons: they come in the Pointer.
		b.Keys = []view.HardKey{{Code: keyExit, Short: true}, {Code: keyBack, Short: true}}
		return b
	case pageKeyboard:
		b.Pages = []view.Page{{Name: pageKeyboard, Title: "Keyboard", Items: keyboardItems(d.shift)}}
		b.Keys = keyboardKeys()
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
