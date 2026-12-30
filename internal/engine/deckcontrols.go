package engine

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/look/view"
)

// The controls of the strip (config.Strip): the strip shows the blocks
// of one controls of the source that shows, on a grid of 8 units, in
// place of the panels of the dials. The source that shows is the first
// whose "when" holds; a source with no "when" always holds. When the
// source changes, its first controls show at once. controls.next and
// controls.first (the controls dial), and a tap on a controls block,
// show other controls of the source: the strip slides to them, or
// changes at once with "change": "none".
//
// A change is one slide of the strip, as one picture (view.Frame): each
// panel that changes moves by the same amount in each frame. A panel
// whose blocks do not change stays in place. A panel with the controls
// block in the two controls stays in place too: only its text changes.
//
// A tap finds its block by its x. A button runs its action; a cycle
// runs its action with {value} as the value after the value now; a
// choice runs its action with {value} as the value of the part under
// the tap. A tap shows on the block for a short time, and a failed
// action draws the amber border for WarnFor.
//
// The big view of a dial (deckbig.go) and the strip view of a press
// (deckstrip.go) show over the controls while they show.

const (
	// slideFor is the time of the slide to other controls, as the
	// mockup's .38 s.
	slideFor = 380 * time.Millisecond
	// slideEvery is the time between two frames of the slide. A frame
	// is one image of the panels that move. The sender keeps the pixels
	// of the two views, so a frame only moves pixels and encodes one
	// JPEG. On the Pi a frame of 3 panels costs about 8.5 ms
	// (BenchmarkSlideFrame), so a frame each 40 ms leaves time for the
	// keys. A slower sender drops frames: the newest frame wins.
	slideEvery = 40 * time.Millisecond
	// tapFor is how long a tap shows on its block.
	tapFor = 180 * time.Millisecond
)

// stripCtl is the state of the controls of the strip.
type stripCtl struct {
	// matched tells, for each source, that its "when" holds.
	matched []bool
	// src is the source that shows, or -1. at is the controls that
	// show, for each source.
	src int
	at  []int
	// values are the states of the blocks with a status, by place.
	values map[blockPlace]state.State
	// slide is the change that runs.
	slide struct {
		on   bool
		from view.Row
		dir  int
		// at is the controls that the slide comes from.
		at    int
		start time.Time
		timer clock.Timer
		gen   int
	}
	// tap is the block that shows a tap; warn the block with a failure.
	tap, warn       blockPlace
	tapPart         int
	tapOn, warnOn   bool
	tapTimer        clock.Timer
	warnTimer       clock.Timer
	tapGen, warnGen int
}

// blockPlace is a block: the source, the controls and the block. item
// is a line of a status block, or -1.
type blockPlace struct{ src, ctl, block, item int }

// initStrip gives the actions of the controls dial.
func (d *deck) initStrip() {
	s := &d.ctl
	s.src = -1
	s.values = map[blockPlace]state.State{}
	d.e.actions[core.ControlsNext] = controlsAction{deck: d}
	d.e.actions[core.ControlsFirst] = controlsAction{deck: d, first: true}
	if d.e.cfg.Strip == nil {
		return
	}
	s.matched = make([]bool, len(d.e.cfg.Strip.Sources))
	s.at = make([]int, len(d.e.cfg.Strip.Sources))
	for n, src := range d.e.cfg.Strip.Sources {
		s.at[n] = src.First
	}
	s.src = d.pickedSource()
}

// startStrip follows the "when" of each source and the status of each
// block.
func (d *deck) startStrip() {
	if d.e.cfg.Strip == nil {
		return
	}
	for n, src := range d.e.cfg.Strip.Sources {
		if src.When.IsSet() {
			d.e.watch(src.When.Source, func(st state.State) {
				if holds := st.Name == src.When.State; holds != d.ctl.matched[n] {
					d.ctl.matched[n] = holds
					d.showSource(d.pickedSource())
				}
			})
		}
		for i, ct := range src.Controls {
			for j, b := range ct.Blocks {
				if b.Status.IsSet() {
					d.bindBlock(blockPlace{n, i, j, -1}, b.Status)
				}
				for k, it := range b.Items {
					d.bindBlock(blockPlace{n, i, j, k}, it.Status)
				}
			}
		}
	}
}

func (d *deck) bindBlock(at blockPlace, s config.Status) {
	d.e.bindStatus(s, nil, func(st state.State) {
		d.ctl.values[at] = st
		if at.src == d.ctl.src && at.ctl == d.ctl.at[at.src] {
			d.drawStrip()
		}
	})
}

// pickedSource gives the first source whose "when" holds, or that has
// none, else -1.
func (d *deck) pickedSource() int {
	for n, src := range d.e.cfg.Strip.Sources {
		if !src.When.IsSet() || d.ctl.matched[n] {
			return n
		}
	}
	return -1
}

// showSource shows the first controls of source n at once.
func (d *deck) showSource(n int) {
	s := &d.ctl
	if s.src == n {
		return
	}
	s.src = n
	if n >= 0 {
		s.at[n] = d.e.cfg.Strip.Sources[n].First
	}
	d.stopSlide()
	d.stopNav()
	d.drawStrip()
}

// moveControls shows the controls at of the source that shows, with
// the change of the config. It does nothing when they show already.
func (d *deck) moveControls(at int) { d.goControls(at, 0) }

// goControls shows the controls at. The slide comes from below for dir
// 1, from above for -1; dir 0 takes it from the order of the controls.
func (d *deck) goControls(at, dir int) {
	s := &d.ctl
	if s.src < 0 {
		return
	}
	n := len(d.e.cfg.Strip.Sources[s.src].Controls)
	at = max(0, min(n-1, at))
	was := s.at[s.src]
	if at == was {
		return
	}
	from := d.controlsRow(s.src, was)
	s.at[s.src] = at
	s.tapOn = false
	d.stopNav()
	if d.e.cfg.Strip.Change == config.ChangeSlide && d.mode == nil && !d.strip.on && !d.big.on {
		if dir == 0 {
			dir = 1
			if at < was {
				dir = -1
			}
		}
		d.startSlide(from, was, dir)
	}
	d.drawStrip()
}

func (d *deck) startSlide(from view.Row, was, dir int) {
	sl := &d.ctl.slide
	d.stopSlide()
	sl.on, sl.from, sl.at, sl.dir, sl.start = true, from, was, dir, d.e.now()
	g := sl.gen
	var tick func()
	tick = func() {
		if g != sl.gen {
			return
		}
		if d.e.now().Sub(sl.start) >= slideFor {
			sl.on, sl.timer = false, nil
		} else {
			sl.timer = d.e.after(slideEvery, tick)
		}
		d.drawStrip()
	}
	sl.timer = d.e.after(slideEvery, tick)
}

func (d *deck) stopSlide() {
	sl := &d.ctl.slide
	sl.gen++
	sl.on = false
	if sl.timer != nil {
		sl.timer.Stop()
		sl.timer = nil
	}
}

// slideShift gives how far the slide came, 0 to 1, with the ease of the
// mockup (cubic-bezier(.2, .8, .2, 1)).
func (d *deck) slideShift() float64 {
	t := float64(d.e.now().Sub(d.ctl.slide.start)) / float64(slideFor)
	return ease(max(0, min(1, t)))
}

// ease is cubic-bezier(.2, .8, .2, 1) at time t: the y of the point
// whose x is t.
func ease(t float64) float64 {
	const x1, y1, x2, y2 = 0.2, 0.8, 0.2, 1.0
	bez := func(u, a, b float64) float64 { return 3*a*u*(1-u)*(1-u) + 3*b*u*u*(1-u) + u*u*u }
	lo, hi := 0.0, 1.0
	for range 30 {
		mid := (lo + hi) / 2
		if bez(mid, x1, x2) < t {
			lo = mid
		} else {
			hi = mid
		}
	}
	return bez((lo+hi)/2, y1, y2)
}

// controlsRow gives the row of blocks of controls at of source n.
func (d *deck) controlsRow(n, at int) view.Row {
	s := &d.ctl
	src := d.e.cfg.Strip.Sources[n]
	ct := src.Controls[at]
	var row view.Row
	for j, b := range ct.Blocks {
		place := blockPlace{n, at, j, -1}
		v := view.Block{Kind: b.Kind, Start: b.Start, Span: b.Span, Icon: b.Icon, Icon2: b.Icon2, Label: b.Label, On: -1, Pressed: -1}
		if s.tapOn && s.tap == place {
			v.Pressed = s.tapPart
		}
		v.Warn = s.warnOn && s.warn == place
		now, has := s.values[place]
		switch b.Kind {
		case view.BlockControls:
			v.Caption, v.Label = src.Label, ct.Name
			v.Pos = strconv.Itoa(at+1) + "/" + strconv.Itoa(len(src.Controls))
			// The controls one turn of the controls dial away.
			if at > 0 {
				v.Above = src.Controls[at-1].Name
			}
			if at+1 < len(src.Controls) {
				v.Below = src.Controls[at+1].Name
			}
		case view.BlockCycle, view.BlockChoice:
			for i, c := range b.Values {
				v.Parts[i], v.Colors[i] = c.Label, c.Color
				if has && c.Value == now.Name {
					v.On = i
				}
			}
			v.Count = len(b.Values)
			if b.Kind == view.BlockCycle {
				v.Value = now.Name
				if v.On >= 0 {
					v.Value = b.Values[v.On].Label
				}
			}
		case view.BlockText:
			v.Caption, v.Label = b.Caption, b.Text
		case view.BlockDial:
			v.Caption = b.Caption
		case view.BlockStatus:
			for k, it := range b.Items {
				st := s.values[blockPlace{n, at, j, k}]
				f := face.Select(face.Spec{}, it.States, st)
				line := it.Label
				if f.Sub != "" {
					line += " · " + f.Sub
				}
				v.Parts[k], v.Tones[k] = line, f.Tone
			}
			v.Count = len(b.Items)
		}
		row.Blocks[row.Count] = v
		row.Count++
	}
	return row
}

// tapControls takes a tap at x on the controls.
func (d *deck) tapControls(x int) {
	s := &d.ctl
	if s.src < 0 {
		return
	}
	at := s.at[s.src]
	unit := x / view.UnitWidth
	for j, b := range d.e.cfg.Strip.Sources[s.src].Controls[at].Blocks {
		if unit < b.Start || unit >= b.Start+b.Span {
			continue
		}
		place := blockPlace{s.src, at, j, -1}
		switch b.Kind {
		case view.BlockControls:
			// The next controls; the last go round to the first.
			d.goControls((at+1)%len(d.e.cfg.Strip.Sources[s.src].Controls), 1)
		case view.BlockButton:
			d.showTap(place, 0)
			d.runBlock(place, *b.Press, nil)
		case view.BlockCycle:
			next := 0
			if now, ok := s.values[place]; ok {
				for i, c := range b.Values {
					if c.Value == now.Name {
						next = (i + 1) % len(b.Values)
					}
				}
			}
			d.showTap(place, 0)
			d.runBlock(place, *b.Press, core.Vars{"value": b.Values[next].Value})
		case view.BlockChoice:
			w := b.Span * view.UnitWidth
			part := min(len(b.Values)-1, (x-b.Start*view.UnitWidth)*len(b.Values)/w)
			d.showTap(place, part)
			d.runBlock(place, *b.Press, core.Vars{"value": b.Values[part].Value})
		}
		return
	}
}

// runBlock runs the action of a block. A failure draws the amber border
// of the block for WarnFor. A composite action shows its steps on the
// strip, as a press does.
func (d *deck) runBlock(place blockPlace, a core.ActionRef, vars core.Vars) {
	name := d.e.cfg.Strip.Sources[place.src].Controls[place.ctl].Blocks[place.block].Label
	if name == "" {
		name = d.e.cfg.Strip.Sources[place.src].Label
	}
	d.runPress(name, a, vars, func(r core.Result, stopped bool) {
		if !r.Failed() || stopped {
			return
		}
		d.e.logFailures("strip "+d.e.cfg.Strip.Sources[place.src].ID+" "+name, r)
		s := &d.ctl
		s.warn, s.warnOn = place, true
		s.warnGen++
		g := s.warnGen
		if s.warnTimer != nil {
			s.warnTimer.Stop()
		}
		s.warnTimer = d.e.after(WarnFor*time.Millisecond, func() {
			if g == s.warnGen {
				s.warnOn = false
				d.drawStrip()
			}
		})
		d.drawStrip()
	})
}

// showTap shows a tap on a block for tapFor.
func (d *deck) showTap(place blockPlace, part int) {
	s := &d.ctl
	s.tap, s.tapPart, s.tapOn = place, part, true
	s.tapGen++
	g := s.tapGen
	if s.tapTimer != nil {
		s.tapTimer.Stop()
	}
	s.tapTimer = d.e.after(tapFor, func() {
		if g == s.tapGen {
			s.tapOn = false
			d.drawStrip()
		}
	})
	d.drawStrip()
}

func (d *deck) stopStrip() {
	d.stopQueue()
	s := &d.ctl
	d.stopSlide()
	d.stopNav()
	s.tapGen++
	s.warnGen++
	for _, t := range []clock.Timer{s.tapTimer, s.warnTimer} {
		if t != nil {
			t.Stop()
		}
	}
}

// drawStrip draws what the strip shows below the configuration mode
// and the strip view of a press: the big view of a dial, else the
// controls, as one frame. A dial with no block of the controls over it
// shows its small panel. During a slide, the panels that change move
// together; see stays.
func (d *deck) drawStrip() {
	if d.mode != nil || d.strip.on {
		return
	}
	var f view.Frame
	if d.big.on {
		v := d.bigView()
		for i := range view.Panels {
			v.Part = i
			f.Panels[i] = view.Panel{Kind: view.PanelBig, Big: v, Last: i == view.Panels-1}
		}
		d.surface.DrawStrip(f)
		return
	}
	s := &d.ctl
	ct := d.shownControls()
	var row view.Row
	if ct != nil {
		row = d.controlsRow(s.src, s.at[s.src])
	}
	for i := range view.Panels {
		f.Panels[i] = d.controlsPanel(ct, row, i)
	}
	if s.slide.on && ct != nil {
		from := &d.e.cfg.Strip.Sources[s.src].Controls[s.slide.at]
		for i := range view.Panels {
			f.From[i] = d.controlsPanel(from, s.slide.from, i)
			f.Moving[i] = !stays(s.slide.from, row, i)
		}
		f.Shift, f.Dir = d.slideShift(), s.slide.dir
	}
	d.surface.DrawStrip(f)
}

// controlsPanel gives what panel i shows for controls ct with the blocks
// row: its part of the row, or the small panel of its dial when no block
// is over it.
func (d *deck) controlsPanel(ct *config.Controls, row view.Row, i int) view.Panel {
	if ct == nil || !ct.Uses(i) {
		return d.panelViews[i]
	}
	return view.Panel{Kind: view.PanelControls, Controls: view.Controls{Row: row, Part: i}, Last: i == view.Panels-1}
}

// stays tells if panel i stays in place in a change from the blocks a
// to the blocks b: it has the same blocks over it in both, or no block
// in both (it shows the small panel of its dial), or only a controls
// block at the same place in both (its text changes in place). A block
// of 2 units or more covers whole panels, so the panels of one block
// stay or move together.
func stays(a, b view.Row, i int) bool {
	x, y := blocksOver(a, i), blocksOver(b, i)
	if len(x) == 1 && len(y) == 1 && x[0].Kind == view.BlockControls && y[0].Kind == view.BlockControls &&
		x[0].Start == y[0].Start && x[0].Span == y[0].Span {
		return true
	}
	if len(x) != len(y) {
		return false
	}
	for k := range x {
		if x[k] != y[k] {
			return false
		}
	}
	return true
}

// blocksOver gives the blocks of a row over panel i.
func blocksOver(r view.Row, i int) []view.Block {
	var out []view.Block
	for _, b := range r.Blocks[:r.Count] {
		if b.Start < 2*i+2 && b.Start+b.Span > 2*i {
			out = append(out, b)
		}
	}
	return out
}

// panelShows tells if the small panel of dial i shows on the strip: no
// view is over the strip, and no block of the controls is over the dial.
func (d *deck) panelShows(i int) bool {
	if d.mode != nil || d.strip.on || d.big.on {
		return false
	}
	c := d.shownControls()
	return c == nil || !c.Uses(i)
}

// stripTapsControls tells if a tap at x goes to the controls: a block
// of the controls is over the dial at x.
func (d *deck) stripTapsControls(x int) bool {
	c := d.shownControls()
	return d.mode == nil && c != nil && c.Uses(x/(2*view.UnitWidth))
}

// shownControls gives the controls that the strip shows, or nil.
func (d *deck) shownControls() *config.Controls {
	s := &d.ctl
	if d.e.cfg.Strip == nil || s.src < 0 {
		return nil
	}
	return &d.e.cfg.Strip.Sources[s.src].Controls[s.at[s.src]]
}

// controlsAction is controls.next and controls.first.
type controlsAction struct {
	deck  *deck
	first bool
}

func (a controlsAction) Do(ctx context.Context, _ core.Exec, args []string) core.Result {
	var err error
	if !a.deck.e.onLoop(ctx, func() { err = a.deck.controlsDo(a.first, args) }) {
		return core.Result{Code: 1, Stderr: "stopped"}
	}
	if err != nil {
		return core.Result{Code: 2, Stderr: err.Error()}
	}
	return core.Result{}
}

func (d *deck) controlsDo(first bool, args []string) error {
	if d.e.cfg.Strip == nil {
		return errors.New("the config has no strip controls")
	}
	if d.ctl.src < 0 {
		return nil
	}
	if first {
		d.moveControls(d.e.cfg.Strip.Sources[d.ctl.src].First)
		return nil
	}
	n := 1
	if len(args) > 0 {
		v, err := strconv.Atoi(strings.TrimPrefix(args[0], "+"))
		if err != nil {
			return errors.New(core.ControlsNext + `: "` + args[0] + `" is not a whole number, such as "+1" or "-1"`)
		}
		n = v
	}
	d.moveControls(d.ctl.at[d.ctl.src] + n)
	return nil
}
