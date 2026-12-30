package engine

import (
	"slices"
	"strings"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// The pages of a player: the home keys, then the pages of the live
// source. Two items are side by side, so that no place is blank.

const (
	itemSize = view.BookWidth / 2
	// screenH is what one screen shows of a page, above its title.
	screenH = view.BookHeight - view.TitleHeight
)

// playerPage is one page.
type playerPage struct {
	// name is the number of the page for the player: no other page of
	// the surface has it.
	name  byte
	title string
	items []*playerItem
}

// playerItem is an item of a page: a key, a block or an app.
type playerItem struct {
	p    *player
	cfg  config.SurfaceItem
	x, y int
	// w is the width: an item that is alone in its row takes all of it.
	w int
	// model is the key, or nil; app the app, or nil.
	model *keyModel
	app   *module.App

	// waits counts the presses of the key that run for longer than the
	// delay of keyViewer.wait.
	waits int
	// now is the state of the status of the block.
	now state.State
	has bool
	// warn shows the failure face of a block or an app.
	warn warner
}

var _ keyViewer = (*playerItem)(nil)

// initPages makes the pages.
func (p *player) initPages() {
	name := byte(0)
	page := func(title string) *playerPage {
		name++
		return &playerPage{name: name, title: title}
	}
	p.home = page("Sources")
	var home []config.SurfaceItem
	for _, id := range p.cfg.Home {
		home = append(home, config.SurfaceItem{Key: id})
	}
	p.home.items = p.newItems(home, 0)
	if p.e.cfg.Strip == nil {
		return
	}
	p.sources = make([]*playerSource, len(p.e.cfg.Strip.Sources))
	for i := range p.cfg.Sources {
		s := &p.cfg.Sources[i]
		n := slices.IndexFunc(p.e.cfg.Strip.Sources, func(c config.StripSource) bool { return c.ID == s.ID })
		src := &playerSource{cfg: s}
		p.sources[n] = src
		var last *playerPage
		height := 0
		for _, g := range s.Groups {
			if last == nil || height*10 >= screenH*8 {
				// A group starts a page only after a page that is 80% full.
				last, height = page(p.e.cfg.Strip.Sources[n].Label), 0
				src.pages = append(src.pages, last)
			}
			items := p.newItems(g, height)
			last.items = append(last.items, items...)
			height += (len(items) + 1) / 2 * itemSize
		}
		src.pages = slices.DeleteFunc(src.pages, func(pg *playerPage) bool { return len(pg.items) == 0 })
	}
}

// newItems makes the items of a group, from the height y on.
func (p *player) newItems(items []config.SurfaceItem, y int) []*playerItem {
	var out []*playerItem
	for _, c := range items {
		i := &playerItem{p: p, cfg: c}
		i.warn = warner{e: p.e, redraw: p.show}
		switch {
		case c.Key != "":
			i.model = p.e.key(c.Key)
			i.model.viewers = append(i.model.viewers, i)
		case c.App != "":
			apps := p.e.d.Modules.Apps()
			n := slices.IndexFunc(apps, func(a module.App) bool { return a.Name == c.App })
			if n < 0 {
				p.log("no module of this tally gives the app " + c.App)
				continue
			}
			i.app = &apps[n]
		}
		i.x, i.y, i.w = len(out)%2*itemSize, y+len(out)/2*itemSize, itemSize
		out = append(out, i)
	}
	if n := len(out); n%2 == 1 {
		out[n-1].w = 2 * itemSize
	}
	return out
}

// items gives the items of all pages.
func (p *player) items() []*playerItem {
	out := slices.Clone(p.home.items)
	for _, s := range p.sources {
		if s != nil {
			for _, pg := range s.pages {
				out = append(out, pg.items...)
			}
		}
	}
	return out
}

// pages gives the pages now, without an app.
func (p *player) pages() []*playerPage {
	out := []*playerPage{p.home}
	if s := p.source(); s != nil {
		out = append(out, s.pages...)
	}
	return out
}

func (pg *playerPage) view() view.Page {
	v := view.Page{Name: pg.name, Title: pg.title}
	for n, i := range pg.items {
		it := i.view()
		it.ID, it.X, it.Y, it.W, it.H = byte(n+1), i.x, i.y, i.w, itemSize
		v.Items = append(v.Items, it)
	}
	return v
}

// touch does a tap or a hold of an item. A touch on a page that does not
// show any more does nothing.
func (p *player) touch(t module.Touch) {
	if p.app != nil {
		p.appTouch(t)
		return
	}
	if t.Page == progressPage {
		return // the touch cleared the work: see input
	}
	for _, pg := range p.pages() {
		if pg.name == t.Page && t.Item > 0 && int(t.Item) <= len(pg.items) {
			pg.items[t.Item-1].touch(t.Hold, pg.name)
			return
		}
	}
	p.log("dropped a touch on a page that is gone")
}

func (i *playerItem) start() {
	if i.cfg.Block != nil && i.cfg.Block.Status.IsSet() {
		i.p.e.bindStatus(i.cfg.Block.Status, nil, func(s state.State) {
			i.now, i.has = s, true
			i.p.show()
		})
	}
}

func (i *playerItem) draw() { i.p.show() }

func (i *playerItem) wait(delay time.Duration) (end func()) {
	waits, ended := false, false
	t := i.p.e.after(delay, func() {
		if !ended {
			waits = true
			i.waits++
			i.p.show()
		}
	})
	return func() {
		if ended {
			return
		}
		ended = true
		t.Stop()
		if waits {
			i.waits--
			i.p.show()
		}
	}
}

func (i *playerItem) view() view.Item {
	switch {
	case i.model != nil:
		f := i.model.face(0)
		long, _ := i.model.gestures()
		// The deck shows a ring while a press of the key runs and while its
		// state is busy. A state in the tone "pending", such as a source
		// that warms, is on the deck a word in another colour: here it has
		// the ring too, because the person looks at this screen and waits.
		waiting := i.waits > 0 || i.model.now.Busy || f.Tone == "pending"
		return view.Item{Face: f, Hold: long, Waiting: waiting && !f.Warn}
	case i.app != nil:
		return view.Item{Face: i.blockFace(i.cfg.Label, view.Face{Icon: i.cfg.Icon})}
	case i.cfg.Block.Kind == view.BlockCycle:
		value := i.now.Name
		for _, c := range i.cfg.Block.Values {
			if i.has && c.Value == value {
				value = c.Label
			}
		}
		return view.Item{Face: i.blockFace(i.cfg.Block.Label, view.Face{Label: value})}
	}
	return view.Item{Face: i.blockFace(i.cfg.Block.Label, view.Face{Icon: i.cfg.Block.Icon})}
}

// blockFace puts the name of a block or an app on its face: at the
// bottom, or in the middle if there is nothing else.
func (i *playerItem) blockFace(name string, f view.Face) view.Face {
	f.Tone, f.Warn = "idle", i.warn.on
	if f.Icon == nil && f.Label == "" {
		f.Label = name
	} else {
		f.Sub = strings.ToUpper(name)
	}
	return f
}

// touch does a tap or a hold. at is the name of the page of the item.
func (i *playerItem) touch(hold bool, at byte) {
	e := i.p.e
	switch {
	case i.model != nil:
		long, _ := i.model.gestures()
		switch {
		case !hold:
			before := e.work.run
			i.model.press(playerPress{})
			if e.work.run != before && e.live.isSource(i.model) {
				i.p.openProgress(at)
			}
		case long:
			i.model.longPress(playerPress{})
		}
	case hold:
	case i.app != nil:
		if err := i.p.openApp(*i.app, at); err != nil {
			i.p.log(i.app.Name + ": " + err.Error())
			i.warn.warn()
		}
	default:
		var vars core.Vars
		if i.cfg.Block.Kind == view.BlockCycle {
			vars = core.Vars{"value": nextValue(i.cfg.Block, i.now, i.has)}
		}
		name := i.cfg.Block.Label
		if name == "" {
			name = i.p.title()
		}
		e.runPress(playerPress{}, name, *i.cfg.Block.Press, vars, func(r core.Result, stopped bool) {
			if r.Failed() && !stopped {
				e.logFailures(i.p.cfg.Name+" "+name, r)
				i.warn.warn()
			}
		})
	}
}
