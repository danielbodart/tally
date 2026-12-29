package engine

import (
	"strconv"
	"time"

	"github.com/danielbodart/tally/internal/core"
)

// A list dial: a turn moves a cursor over the items of its source (the
// list convention of panel.ListSpec), and a press runs the list's
// select action with the item at the cursor. The cursor goes back to
// the item now after the theme's list idle time with no turn. While the
// cursor rests, it follows the item now.

// followList takes a new state of a list dial's source: a cursor that
// rests goes to the item now; a cursor on the item now rests again.
func (c *dialControl) followList() {
	if c.d.List == nil {
		return
	}
	l := c.d.Panel.List
	now, n := l.Current(c.now), l.Count(c.now)
	switch {
	case !c.browsing:
		c.cursor = max(now, 0)
	case c.cursor == now:
		c.rest()
	}
	c.cursor = max(0, min(n-1, c.cursor))
}

// scroll moves the cursor, with no wrap, and starts the idle time again.
func (c *dialControl) scroll(ticks int) {
	n := c.d.Panel.List.Count(c.now)
	if n == 0 {
		return
	}
	c.cursor = max(0, min(n-1, c.cursor+ticks))
	c.browsing = true
	c.touchList()
	c.draw()
}

// touchList starts the idle time of the cursor again.
func (c *dialControl) touchList() {
	c.idle.stop()
	g := c.idle.gen
	d := time.Duration(c.e.look.Theme.List.Idle * float64(time.Millisecond))
	c.idle.timer = c.e.after(d, func() {
		if g == c.idle.gen && c.browsing {
			c.rest()
			c.draw()
		}
	})
}

// rest puts the cursor back on the item now.
func (c *dialControl) rest() {
	c.idle.stop()
	c.browsing = false
	c.cursor = max(c.d.Panel.List.Current(c.now), 0)
}

// selectItem runs the select action with the item at the cursor. The
// cursor stays on the item until the source tells it is the item now,
// or until the idle time ends.
func (c *dialControl) selectItem() {
	l := c.d.Panel.List
	if l.Count(c.now) == 0 {
		return
	}
	i := c.cursor
	vars := core.Vars{"value": l.Value(c.now, i), "item": l.Item(c.now, i), "index": strconv.Itoa(i)}
	if c.browsing {
		c.touchList()
	}
	c.act(c.d.List.Select, vars, "select", nil)
}
