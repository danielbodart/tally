package engine

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/look/view"
)

// The deck: the Stream Deck, with its keys, its dials and its touch
// strip. It has all that belongs to this one surface: the page, the
// gestures, the waiting rings, the strip and its controls, the
// configuration mode, the brightness and the sleep. The equipment and
// the state of it are the Engine's. The loop of the engine runs every
// method.

// deck is the state of the Stream Deck.
type deck struct {
	e       *Engine
	surface Surface

	// keys and dials are the controls of the page that shows; pages has
	// the controls of every page: see deckpages.go.
	keys  [config.KeyCount]*deckKey
	dials [config.DialCount]*dialControl
	pages pages

	// base is the look of the config without the saved overrides. The
	// look now is Engine.look.
	base config.Look
	// keyViews and panelViews are the newest views of the controls. The
	// configuration mode draws over them; they show again when it ends.
	keyViews   [config.KeyCount]view.Key
	panelViews [config.DialCount]view.Panel
	// holds is the state of each dial's push, for the chord.
	holds [config.DialCount]hold
	// mode is the configuration mode, or nil.
	mode *mode
	// sleep is the state of the sleep with its source.
	sleep sleep
	// blink is the shared clock of the blinking keys.
	blink blinker
	// gest is the state of the gestures of each key.
	gest [config.KeyCount]keyGesture
	// waits are the waiting rings of the keys.
	waits [config.KeyCount]keyBusy
	// strip is the view over the strip: see deckstrip.go.
	strip stripState
	// bright is the built-in brightness: see deckbrightness.go.
	bright brightness
	// ctl is the controls of the strip: see deckcontrols.go. nav is the
	// navigation of the controls: see decknav.go. big is the big view of
	// a dial: see deckbig.go.
	ctl stripCtl
	nav stepper
	big bigState
}

// newDeck makes the deck with the controls of every page, and gives the
// engine the built-in actions and sources of the deck.
func newDeck(e *Engine) *deck {
	d := &deck{e: e, surface: e.d.Surface, base: e.look}
	if e.d.Base != nil {
		d.base = *e.d.Base
	}
	d.nav = stepper{e: e, run: d.runStep}
	d.initBrightness()
	d.initPages()
	d.initStrip()
	return d
}

// start draws the deck, and follows the state of its controls.
func (d *deck) start() {
	d.drawAll()
	for _, c := range d.pages.dials {
		c.start()
	}
	d.startStrip()
	d.startSleep()
	d.followPages()
}

// save keeps the edited values before the engine stops: those of the
// configuration mode, and a change of the brightness that waits.
func (d *deck) save() {
	d.leave(true, "stop")
	d.saveNow()
}

// stop stops the timers of the deck.
func (d *deck) stop() {
	d.strip.gen++
	if d.strip.timer != nil {
		d.strip.timer.Stop()
	}
	d.stopStrip()
	d.big.gen++
	if d.big.timer != nil {
		d.big.timer.Stop()
	}
	d.stopGestures(false)
	d.stopBusy()
	d.blink.gen++
	if d.blink.timer != nil {
		d.blink.timer.Stop()
		d.blink.timer = nil
	}
	if d.mode != nil {
		d.mode.stop()
	}
	for _, c := range d.pages.dials {
		c.stop()
	}
}

// drawAll draws every key and panel from the state of its control.
func (d *deck) drawAll() {
	for i, k := range d.keys {
		if k == nil {
			d.drawKey(i, view.Key{Kind: view.KeyBlank})
			continue
		}
		k.draw()
	}
	for i, c := range d.dials {
		if c == nil {
			d.drawPanel(i, view.Panel{Kind: view.PanelBlank, Last: i == config.DialCount-1})
			continue
		}
		c.draw()
	}
	if d.mode != nil || d.strip.on || d.big.on || d.shownControls() != nil {
		d.drawStrip()
	}
}

// drawKey keeps the view of a control's key and shows it. A face gets
// the key area of the look that shows; the test pattern of the
// configuration mode replaces every key.
func (d *deck) drawKey(i int, k view.Key) {
	d.keyViews[i] = k
	d.showKey(i)
}

func (d *deck) showKey(i int) {
	k := d.withBusy(i, d.withHold(i, d.blinkTone(d.keyViews[i])))
	area, pattern := d.e.look.KeyArea, false
	if d.mode != nil {
		var l config.Look
		l, pattern = d.mode.shown()
		area = l.KeyArea
	}
	switch {
	case pattern:
		k = view.Key{Kind: view.KeyCalibration, Area: area}
	case k.Kind == view.KeyFace:
		k.Area = area
	}
	d.surface.DrawKey(i, k)
	d.syncBlink()
}

// drawPanel keeps the view of a dial's panel and shows it, unless the
// configuration mode shows.
func (d *deck) drawPanel(i int, p view.Panel) {
	d.panelViews[i] = p
	switch {
	case d.ctl.slide.on && d.mode == nil && !d.strip.on:
		// The panel may be a part of the slide: the next frame shows it.
		d.drawStrip()
	case d.panelShows(i):
		d.surface.DrawPanel(i, p)
	case d.big.on && d.big.dial == i:
		d.drawStrip()
	}
}

// input acts on key down (key up for a key with a gesture: see
// deckgesture.go), dial down (dial up for the chord dials), dial turn and a
// strip tap (the press of the dial below it). In the
// configuration mode all input goes to the mode. While the deck sleeps,
// and for a short time after a wake by the deck, input does nothing:
// see decksleep.go.
func (d *deck) input(ev input.Event) {
	if ev.Kind == input.Lost {
		d.holds = [config.DialCount]hold{}
		d.sleep.forget()
		d.stopGestures(false)
		d.hideStrip()
		d.closeBig(false)
		if d.mode != nil {
			d.leave(true, "the deck is gone")
		}
		return
	}
	if (ev.Kind == input.KeyDown || ev.Kind == input.KeyUp) && d.orphanRelease(ev.Index, ev.Kind == input.KeyDown) {
		return
	}
	if d.swallow(ev) {
		return
	}
	d.clearFailures(ev.Kind)
	if d.stripInput(stripKind(ev.Kind)) {
		if ev.Kind == input.DialDown && isChordDial(ev.Index) {
			// The push closed the strip view. It can still be the first
			// push of the chord.
			d.chord(ev.Index, true)
			d.holds[ev.Index].quiet = true
		}
		return
	}
	if d.mode != nil {
		d.mode.touch()
	}
	if d.mode == nil && d.big.on {
		switch {
		case ev.Kind == input.StripTap:
			// A tap closes the big view, and does nothing else.
			d.closeBig(false)
			return
		case (ev.Kind == input.DialDown || ev.Kind == input.DialTurn) && ev.Index != d.big.dial:
			d.closeBig(false)
		}
	}
	switch ev.Kind {
	case input.KeyDown, input.KeyUp:
		if ev.Index < 0 || ev.Index >= len(d.keys) {
			return
		}
		if d.mode != nil {
			d.mode.key(ev.Kind == input.KeyDown)
			return
		}
		d.keyInput(ev.Index, ev.Kind == input.KeyDown)
	case input.DialDown, input.DialUp:
		if ev.Index < 0 || ev.Index >= len(d.dials) {
			return
		}
		if isChordDial(ev.Index) {
			d.chord(ev.Index, ev.Kind == input.DialDown)
			return
		}
		if ev.Kind == input.DialDown {
			d.press(ev.Index)
		}
	case input.StripTap:
		if d.stripTapsControls(ev.X) {
			d.tapControls(ev.X)
			return
		}
		if ev.Index >= 0 && ev.Index < len(d.dials) {
			d.press(ev.Index)
		}
	case input.DialTurn:
		if ev.Index < 0 || ev.Index >= len(d.dials) {
			return
		}
		if d.mode != nil {
			d.mode.turn(ev.Index, ev.Ticks)
			return
		}
		if d.navTurn(ev.Index, ev.Ticks) {
			return
		}
		if d.dials[ev.Index] != nil {
			d.dials[ev.Index].turn(ev.Ticks)
		}
	}
}

// press is the press of a dial: its command, or in the configuration
// mode the mode's action.
func (d *deck) press(i int) {
	if d.mode != nil {
		d.mode.press(i)
		return
	}
	if d.navPress(i) {
		return
	}
	if d.dials[i] != nil {
		d.dials[i].press()
	}
}

// clearFailures clears the failure marks at an input: a key down, a
// dial down or turn, or a strip tap. A key down also closes a work
// queue that ended: the strip shows its controls again. A touch, a push
// and a turn close the queue by the rules of the strip view (see
// stripInput).
func (d *deck) clearFailures(k input.Kind) {
	switch k {
	case input.KeyDown, input.DialDown, input.DialTurn, input.StripTap:
	default:
		return
	}
	d.e.clearMarks()
	if k == input.KeyDown && d.strip.q.run != nil && d.strip.q.ended && d.mode == nil {
		d.closeQueue()
	}
}
