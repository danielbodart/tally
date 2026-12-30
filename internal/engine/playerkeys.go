package engine

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/look/view"
)

// The hard keys of a player follow the live source. A key that fails
// makes the player buzz, because it has no face.

// hard gives the hard keys now.
func (p *player) hard() []config.HardKey {
	if s := p.source(); s != nil {
		return s.cfg.Hard
	}
	return p.cfg.Hard
}

func hardView(h config.HardKey) view.HardKey {
	return view.HardKey{Code: h.Code, Short: h.Press != nil || h.Key != "" || h.Step != "" || h.Signal != nil,
		Long: h.Hold != nil, Repeats: h.Repeat, Signal: h.Signal}
}

// key does an event of a hard key.
func (p *player) key(k module.Key) {
	keys := p.hard()
	if p.app != nil {
		if k.Code == core.KeyExit {
			if k.Kind == module.KeyPress {
				p.closeApp()
			}
			return
		}
		if p.app.takes(k.Code) {
			p.appInput(k)
			return
		}
		// Only the keys of the surface, such as the volume, act now.
		keys = p.underApp()
	}
	for i := range keys {
		if keys[i].Code == k.Code {
			p.hardKey(&keys[i], k.Kind)
			return
		}
	}
}

func (p *player) hardKey(h *config.HardKey, kind module.KeyKind) {
	switch kind {
	case module.KeyPress, module.KeyRepeat:
		p.repeated = kind == module.KeyRepeat
		switch {
		case h.Step != "":
			p.step(h)
		case h.Key != "":
			if k := p.e.key(h.Key); k.k.Press != nil {
				k.press(playerPress{p: p, failed: p.out.Fail})
			} else {
				k.longPress(playerPress{p: p, failed: p.out.Fail})
			}
		case h.Press != nil && !(p.repeated && p.repeating[h.Code] > 0):
			// A repeat waits for the press before it, so that no presses
			// are left when the key goes up.
			p.repeating[h.Code]++
			p.run(p.hardTitle(h), *h.Press, func() { p.repeating[h.Code]-- })
		}
	case module.KeyHold:
		if h.Hold != nil {
			p.run(p.hardTitle(h)+" hold", *h.Hold, nil)
		}
	case module.KeyRelease:
		if h.Step != "" && p.repeated {
			p.nav.drop()
		}
	}
}

// step does a step of the navigation of the live source.
func (p *player) step(h *config.HardKey) {
	nav, title := p.source().cfg.Navigation, p.title()+" navigation"
	add := func(dir direction) {
		if p.repeated && p.nav.left > 0 {
			return // the rate is slower than the repeats
		}
		p.nav.add(nav, title, dir, 1)
	}
	switch h.Step {
	case "up":
		add(stepUp)
	case "down":
		add(stepDown)
	case "left":
		add(stepLeft)
	case "right":
		add(stepRight)
	case "ok":
		p.nav.press(title, *nav.OK)
	case "back":
		p.nav.press(title, *nav.Back)
	}
}

// title names the live source, else the surface.
func (p *player) title() string {
	if p.source() != nil {
		return p.e.cfg.Strip.Sources[p.e.live.src].Label
	}
	return p.cfg.Name
}

func (p *player) hardTitle(h *config.HardKey) string { return p.title() + " " + h.Name }

// run runs the action of a hard key. ended may be nil.
func (p *player) run(title string, a core.ActionRef, ended func()) {
	p.e.runPress(playerPress{p: p, failed: p.out.Fail}, title, a, nil, func(r core.Result, stopped bool) {
		if ended != nil {
			ended()
		}
		if r.Failed() && !stopped {
			p.e.logFailures(p.cfg.Name+" "+title, r)
		}
	})
}
