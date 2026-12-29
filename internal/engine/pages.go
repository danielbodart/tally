package engine

import (
	"context"
	"errors"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/state"
)

// Pages: a page is a set of keys and dials over the config's own ones
// (the page "base"). A slot that a page sets shows the page's key or
// dial; the other slots show the config's own. Every control runs from
// the start, on every page: its source and its triggers. Only the
// controls of the page that shows draw and take input.
//
// A page shows by the action page.show, and by its "when": while the
// source has the state, the page shows; when the state changes, the
// page before shows again. The last of the two wins. page.back shows the
// page before the last page.show, else the page that a "when" gives,
// else base. It skips a page whose "when" no longer holds. It goes back
// through 16 pages at most. The chord of the configuration mode works on every page.

// pages is the state of the pages.
type pages struct {
	// sets are the controls of each page by slot: base first, then the
	// pages of the config. ids are their names.
	sets []controlSet
	ids  []string
	// keys and dials are all the controls, each once.
	keys  []*commandKey
	dials []*dialControl
	// active is the page that shows. history holds the pages before
	// each page.show.
	active  int
	history []int
	// matched tells, for each page of the config, that its "when" holds.
	matched []bool
	// emits are the emits of the open "page" sources.
	emits map[int]func(state.State)
	next  int
}

// controlSet is the controls of one page, slot by slot.
type controlSet struct {
	keys  [config.KeyCount]control
	dials [config.DialCount]*dialControl
}

// initPages makes the controls of every page, and shows base.
func (e *Engine) initPages() {
	p := &e.pages
	p.emits = map[int]func(state.State){}
	var base controlSet
	for i, k := range e.cfg.Keys {
		if k, ok := k.(*config.CommandKey); ok {
			c := newCommandKey(e, i, e.cfg.KeySlot(i), k)
			base.keys[i] = c
			p.keys = append(p.keys, c)
		}
	}
	for i, d := range e.cfg.Dials {
		if d != nil {
			c := newDialControl(e, i, e.cfg.DialSlot(i), d)
			base.dials[i] = c
			p.dials = append(p.dials, c)
		}
	}
	p.sets, p.ids = []controlSet{base}, []string{config.BasePage}
	for n, pg := range e.cfg.Pages {
		set := base
		for i, k := range pg.Keys {
			if k, ok := k.(*config.CommandKey); ok {
				c := newCommandKey(e, i, e.cfg.PageKeySlot(n, i), k)
				set.keys[i] = c
				p.keys = append(p.keys, c)
			}
		}
		for i, d := range pg.Dials {
			if d != nil {
				c := newDialControl(e, i, e.cfg.PageDialSlot(n, i), d)
				set.dials[i] = c
				p.dials = append(p.dials, c)
			}
		}
		p.sets = append(p.sets, set)
		p.ids = append(p.ids, pg.ID)
	}
	p.matched = make([]bool, len(e.cfg.Pages))
	e.keys, e.dials = base.keys, base.dials
	e.actions[core.PageShow] = pageAction{e: e}
	e.actions[core.PageBack] = pageAction{e: e, back: true}
	e.sources[core.PageSource] = pageSource{e}
}

// followPages watches the source of each page's "when".
func (e *Engine) followPages() {
	for n, pg := range e.cfg.Pages {
		if !pg.When.IsSet() {
			continue
		}
		e.watch(pg.When.Source, func(s state.State) { e.followPage(n, s.Name == pg.When.State) })
	}
}

// followPage takes a change of a page's "when": the page shows when it
// starts to hold; when it ends, the page that another "when" gives (else
// base) shows, if the page still shows.
func (e *Engine) followPage(n int, holds bool) {
	p := &e.pages
	if p.matched[n] == holds {
		return
	}
	p.matched[n] = holds
	if holds {
		p.history = nil
		e.showPage(n+1, "when")
		return
	}
	if p.active == n+1 {
		p.history = nil
		e.showPage(e.followed(), "when")
	}
}

// followed gives the page of the first "when" that holds, else base.
func (e *Engine) followed() int {
	for n, m := range e.pages.matched {
		if m {
			return n + 1
		}
	}
	return 0
}

// showPage shows page n: its controls draw and take input. A key hold
// ends without its action, and the waiting rings go.
func (e *Engine) showPage(n int, why string) {
	p := &e.pages
	if p.active == n {
		return
	}
	p.active = n
	e.stopGestures(true)
	e.stopBusy()
	e.keys, e.dials = p.sets[n].keys, p.sets[n].dials
	for _, k := range p.keys {
		k.endBusy = nil
		k.followBusy()
	}
	e.log("page: " + p.ids[n] + " (" + why + ")")
	e.drawAll()
	s := e.pageState()
	for _, emit := range p.emits {
		emit(s)
	}
}

func (e *Engine) pageState() state.State { return state.New(e.pages.ids[e.pages.active]) }

// pageAction is page.show and page.back.
type pageAction struct {
	e    *Engine
	back bool
}

func (a pageAction) Do(ctx context.Context, _ core.Exec, args []string) core.Result {
	var err error
	if !a.e.onLoop(ctx, func() { err = a.e.pageDo(a.back, args) }) {
		return core.Result{Code: 1, Stderr: "stopped"}
	}
	if err != nil {
		return core.Result{Code: 2, Stderr: err.Error()}
	}
	return core.Result{}
}

// pageDo runs page.show or page.back on the loop.
func (e *Engine) pageDo(back bool, args []string) error {
	p := &e.pages
	if back {
		to := e.followed()
		for n := len(p.history); n > 0; n-- {
			h := p.history[n-1]
			p.history = p.history[:n-1]
			if e.pageHolds(h) {
				to = h
				break
			}
		}
		e.showPage(to, core.PageBack)
		return nil
	}
	if len(args) != 1 {
		return errors.New(core.PageShow + " needs the id of a page")
	}
	for n, id := range p.ids {
		if id == args[0] {
			if n != p.active {
				if len(p.history) == maxPageHistory {
					p.history = append(p.history[:0], p.history[1:]...)
				}
				p.history = append(p.history, p.active)
			}
			e.showPage(n, core.PageShow)
			return nil
		}
	}
	return errors.New(core.PageShow + `: no page "` + args[0] + `"`)
}

// maxPageHistory is the most pages that page.back can go back through:
// a loop of page.show forgets the oldest.
const maxPageHistory = 16

// pageHolds tells if page n can show again by page.back: base and a page
// with no "when" can; a page with a "when" can while it holds.
func (e *Engine) pageHolds(n int) bool {
	if n == 0 || !e.cfg.Pages[n-1].When.IsSet() {
		return true
	}
	return e.pages.matched[n-1]
}

// pageSource is the source of the page that shows.
type pageSource struct{ e *Engine }

func (s pageSource) Open(_ core.Env, emit func(state.State)) core.Handle {
	p := &s.e.pages
	id := p.next
	p.next++
	p.emits[id] = emit
	emit(s.e.pageState())
	return pageHandle{e: s.e, id: id, emit: emit}
}

type pageHandle struct {
	e    *Engine
	id   int
	emit func(state.State)
}

func (h pageHandle) Refresh(done func()) {
	h.emit(h.e.pageState())
	if done != nil {
		h.e.post(done)
	}
}

func (h pageHandle) Close() { delete(h.e.pages.emits, h.id) }
