package engine

import (
	"math"
	"strconv"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/view"
)

// The big view of a dial (config.Dial.Big): a turn or a push of the dial
// shows its view over the whole strip, for the hold time after the last
// turn or push. A tap on the strip closes it. Input on another dial
// closes it, and then acts as usual.
//
//   - A level dial shows a large number, a bar and two captions. A turn
//     and a push run their actions as usual.
//   - A list dial shows 8 tiles of the same size. The first turn opens
//     the view with the highlight on the item now. Each turn after it
//     moves the highlight, and wraps round at the ends. When the
//     highlight passes an edge, the row moves by one tile. A push
//     selects the item under the highlight and closes the view. At the
//     end of the hold time, the view selects that item too, if it is
//     not the item now. A tap closes the view with no select.

// bigTick is the time between two draws of the bar of the hold time.
const bigTick = 250 * time.Millisecond

// bigState is the big view that shows, if one does.
type bigState struct {
	on   bool
	dial int
	// win is the first item of the row of a list.
	win   int
	until time.Time
	hold  time.Duration
	timer clock.Timer
	gen   int
}

// holdFor is the one hold time (theme.strip.holdMs): of a big view with no
// holdMs of its own, and of a task of the work queue that ended well.
func (e *Engine) holdFor() time.Duration {
	return time.Duration(e.look.Theme.Strip.HoldFor * float64(time.Millisecond))
}

// bigOpen tells if the big view of the dial shows.
func (c *dialControl) bigOpen() bool { return c.deck.big.on && c.deck.big.dial == c.i }

// openBig shows the big view of a dial, or starts its hold time again.
func (d *deck) openBig(c *dialControl) {
	b := &d.big
	if b.on && b.dial != c.i {
		d.closeBig(false)
	}
	if !b.on {
		d.stopSlide()
	}
	b.on, b.dial = true, c.i
	b.hold = time.Duration(c.d.Big.Hold) * time.Millisecond
	if c.d.Big.Hold == 0 {
		b.hold = d.e.holdFor()
	}
	b.until = d.e.now().Add(b.hold)
	d.tickBig()
	d.drawStrip()
}

// tickBig draws the bar of the hold time each bigTick, and ends the
// view at the end of the hold time.
func (d *deck) tickBig() {
	b := &d.big
	b.gen++
	if b.timer != nil {
		b.timer.Stop()
	}
	g := b.gen
	left := b.until.Sub(d.e.now())
	b.timer = d.e.after(min(bigTick, max(left, 0)), func() {
		if g != b.gen || !b.on {
			return
		}
		if !d.e.now().Before(b.until) {
			d.endBig()
			return
		}
		d.tickBig()
		d.drawStrip()
	})
}

// endBig ends the view at the end of its hold time: a list dial selects
// the item under the highlight, if it is not the item now.
func (d *deck) endBig() {
	defer d.stepsBack()
	c := d.dials[d.big.dial]
	if c != nil && c.d.List != nil {
		l := c.d.Panel.List
		if n := l.Count(c.now); n > 0 && c.cursor != l.Current(c.now) {
			d.closeBig(true)
			return
		}
	}
	d.closeBig(false)
}

// closeBig takes the big view away. With pick, a list dial selects the
// item under the highlight first.
func (d *deck) closeBig(pick bool) {
	b := &d.big
	if !b.on {
		return
	}
	b.on = false
	b.gen++
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	c := d.dials[b.dial]
	if c != nil && c.d.List != nil {
		if pick {
			c.selectAt(c.cursor)
		}
		c.rest()
		c.draw()
	}
	d.drawStrip()
}

// bigTurn takes a turn of a dial with a big view.
func (c *dialControl) bigTurn(ticks int) {
	if c.d.List == nil {
		c.turns.Add(ticks)
		c.deck.openBig(c)
		return
	}
	l := c.d.Panel.List
	n := l.Count(c.now)
	if n == 0 {
		c.deck.openBig(c)
		return
	}
	if !c.bigOpen() {
		c.cursor = max(l.Current(c.now), 0)
		c.browsing = true
		c.idle.stop()
		c.deck.big.win = 0
		if n > view.BigTiles && c.cursor >= view.BigTiles {
			c.deck.big.win = c.cursor - (view.BigTiles - 1)
		}
		c.deck.openBig(c)
		return
	}
	mod := func(v int) int { return ((v % n) + n) % n }
	c.cursor = mod(c.cursor + ticks)
	if n > view.BigTiles {
		b := &c.deck.big
		if mod(c.cursor-b.win) > view.BigTiles-1 {
			if ticks > 0 {
				b.win = mod(c.cursor - (view.BigTiles - 1))
			} else {
				b.win = c.cursor
			}
		}
	}
	c.deck.openBig(c)
}

// bigPress takes a push of a dial with a big view.
func (c *dialControl) bigPress() {
	if c.d.List == nil {
		if c.d.Press != nil {
			c.act(*c.d.Press, nil, "press", nil)
		}
		c.deck.openBig(c)
		return
	}
	if c.bigOpen() {
		c.deck.closeBig(true)
		return
	}
	c.bigTurn(0)
}

// selectAt runs the select action of a list dial with item i.
func (c *dialControl) selectAt(i int) {
	l := c.d.Panel.List
	if l.Count(c.now) == 0 {
		return
	}
	vars := core.Vars{"value": l.Value(c.now, i), "item": l.Item(c.now, i), "index": strconv.Itoa(i)}
	c.act(c.d.List.Select, vars, "select", nil)
}

// bigView gives the big view that shows.
func (d *deck) bigView() view.Big {
	b := &d.big
	c := d.dials[b.dial]
	if c == nil {
		return view.Big{}
	}
	var v view.Big
	if b.hold > 0 {
		v.Left = jsfmt.RoundTo(max(0, float64(b.until.Sub(d.e.now()))/float64(b.hold)), 100)
	}
	if c.d.List != nil {
		v.Kind = view.BigList
		l := c.d.Panel.List
		n := l.Count(c.now)
		now := l.Current(c.now)
		v.Count = min(n, view.BigTiles)
		for k := range v.Count {
			i := (b.win + k) % n
			value := l.Value(c.now, i)
			v.Tiles[k] = view.Tile{Caption: value, Name: l.Item(c.now, i), Now: i == now, Selected: i == c.cursor,
				Live: c.live[value], Seam: n > view.BigTiles && k > 0 && i == 0}
		}
		return v
	}
	p := c.view()
	v.Kind, v.Caption, v.Unit = view.BigLevel, p.Level.Label, "%"
	v.Value = "--"
	if p.Level.HasValue {
		v.Value = jsfmt.String(math.Round(p.Level.Value))
		v.Fraction = max(0, min(1, p.Level.Value/100))
	}
	v.Muted = p.Level.Muted
	v.Detail = face.Fill(c.d.Big.Detail, c.now)
	v.Hint = c.d.Big.Hint
	v.Icon = c.d.Big.Icon
	return v
}
