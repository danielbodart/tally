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

// touch gives the app a touch on one of its pages.
func (p *player) appTouch(t module.Touch) {
	i := int(t.Page) - appPage
	if i < 0 || i >= len(p.app.book.Pages) {
		return // it was on its way when the app opened
	}
	t.Page = p.app.book.Pages[i].Name
	p.appInput(t)
}

// appKeys gives the hard keys while the app is open.
func (p *player) appKeys() []view.HardKey {
	out := append([]view.HardKey{{Code: core.KeyExit, Short: true}}, p.app.book.Keys...)
	for _, h := range p.underApp() {
		out = append(out, hardView(h))
	}
	return out
}

var padKeys = []uint16{core.KeyOK, core.KeyMenu, core.KeyUp, core.KeyDown}

// underApp gives the keys of the surface that still act while the app is
// open: those of the source do not. A trackpad takes OK and Menu as the
// buttons of the mouse, and Up and Down as its wheel. In a gamepad, Power
// does nothing: its short press can switch the room off, and in a game a
// thumb is near it. Exit and then Power still work.
func (p *player) underApp() []config.HardKey {
	pad := slices.ContainsFunc(p.app.book.Pages, func(pg view.Page) bool { return pg.Pad })
	gamepad := slices.ContainsFunc(p.app.book.Pages, func(pg view.Page) bool { return pg.Gamepad })
	var out []config.HardKey
	for _, h := range p.cfg.Hard {
		if h.Code == core.KeyExit || p.app.takes(h.Code) || pad && slices.Contains(padKeys, h.Code) || gamepad && h.Code == core.KeyPower {
			continue
		}
		out = append(out, h)
	}
	return out
}
