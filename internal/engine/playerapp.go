package engine

import (
	"slices"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// playerApp is an app of a module that is open on a player.
type playerApp struct {
	session module.Session
	book    view.Book
	// back is the name of the page to show at the end.
	back byte
}

// appPage is the name of the first page of an app. The names of the
// pages of the player are smaller.
const appPage = 200

// openApp opens an app from an item of a page.
func (p *player) openApp(a module.App, back byte) error {
	app := &playerApp{back: back}
	s, err := a.Open(host{p.e}, func(b view.Book) {
		app.book = b
		if p.app == app {
			p.show()
		}
	})
	if err != nil {
		return err
	}
	app.session = s
	p.nav.stop()
	p.app = app
	p.turn++
	p.log(a.Name + ": open")
	p.show()
	return nil
}

// closeApp ends the app, if one is open, and shows its page again.
func (p *player) closeApp() {
	if p.app == nil {
		return
	}
	p.app.session.Close()
	p.open = p.app.back
	p.app = nil
	p.turn++
	p.log("the app is closed")
	p.show()
}

func (p *player) appInput(in any) {
	if !p.app.session.Input(in) {
		p.closeApp()
		return
	}
	if g, ok := p.app.session.(module.Gamepad); ok {
		if _, tilt := in.(module.Tilt); tilt {
			p.out.Sticks(g.Sticks())
			if n := g.Buzz(); n > 0 {
				p.out.Buzz(n)
			}
		}
	}
}

func (a *playerApp) pages() []view.Page {
	out := slices.Clone(a.book.Pages)
	for i := range out {
		out[i].Name = appPage + byte(i)
	}
	return out
}

func (a *playerApp) takes(code uint16) bool {
	return slices.ContainsFunc(a.book.Keys, func(k view.HardKey) bool { return k.Code == code })
}

// name gives the name that the app has for a page of the player. It is 0
// for a page that is not one of the app.
func (a *playerApp) name(page byte) byte {
	i := int(page) - appPage
	if i < 0 || i >= len(a.book.Pages) {
		return 0
	}
	return a.book.Pages[i].Name
}

// appTouch gives the app a touch on one of its pages.
func (p *player) appTouch(t module.Touch) {
	if t.Page = p.app.name(t.Page); t.Page != 0 { // else it was on its way when the app opened
		p.appInput(t)
	}
}

// appKey gives the app a hard key, with the page that shows.
func (p *player) appKey(k module.Key) {
	k.Page = p.app.name(k.Page)
	p.appInput(k)
}

// appKeys gives the hard keys while the app is open.
func (p *player) appKeys() []view.HardKey {
	out := append([]view.HardKey{{Code: core.KeyExit, Short: true}}, p.app.book.Keys...)
	for _, h := range p.underApp() {
		out = append(out, hardView(h))
	}
	return out
}

// underApp gives the keys of the surface that still act while the app is
// open: those of the source do not. The app can take a key with no function,
// so that it does nothing.
func (p *player) underApp() []config.HardKey {
	var out []config.HardKey
	for _, h := range p.cfg.Hard {
		if h.Code != core.KeyExit && !p.app.takes(h.Code) {
			out = append(out, h)
		}
	}
	return out
}
