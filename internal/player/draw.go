package player

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

const (
	// inset is the black edge of a face: two faces side by side have twice
	// as much between them.
	inset = 2

	// unit is the unit of the times of package wire.
	unit = 20 * time.Millisecond

	// maxItems fit in a block.
	maxPages, maxItems = 8, 200
	// maxDrawn is how many drawings stay in memory.
	maxDrawn = 1000
)

// drawing is one picture before it is a face: an SVG at a place on a face
// of W x H px. It is the key of the cache.
type drawing struct {
	svg  string
	x, y int
	w, h int
}

// drawn is a drawing as a Face block and its Shape blocks.
type drawn struct {
	id     wire.ID
	blocks link.Blocks
	err    error
}

// book is a drawn view.Book.
type book struct {
	id     wire.ID
	blocks link.Blocks
	pages  map[wire.ID]byte // the Name of each page
}

// drawer turns books into blocks. Only one goroutine uses it.
type drawer struct {
	r     render.Renderer
	v     Vectors
	log   func(string)
	cache map[drawing]drawn
	told  map[string]bool
}

func newDrawer(r render.Renderer, v Vectors, log func(string)) *drawer {
	d := &drawer{r: r, v: v, log: log, cache: map[drawing]drawn{}, told: map[string]bool{}}
	d.setLayout(r.Layout)
	return d
}

func (d *drawer) setLayout(l theme.Layout) {
	if l == (theme.Layout{}) {
		l = theme.Defaults()
	}
	d.r.Layout = l
}

// once logs a line the first time.
func (d *drawer) once(format string, a ...any) {
	if s := "player: " + fmt.Sprintf(format, a...); !d.told[s] {
		d.told[s] = true
		d.log(s)
	}
}

// add puts a block in a book. It is 0 for a block that is too large.
func add(to link.Blocks, b []byte) (wire.ID, error) {
	if len(b) > wire.MaxBlock {
		return 0, fmt.Errorf("a block of %d bytes is too large", len(b))
	}
	id := wire.IDOf(b)
	to[id] = b
	return id, nil
}

// book draws a book. ok is false for a book with no page.
func (d *drawer) book(v view.Book) (b book, ok bool) {
	if len(v.Pages) == 0 {
		return book{}, false
	}
	if len(d.cache) > maxDrawn {
		clear(d.cache)
	}
	pages := v.Pages
	if len(pages) > maxPages {
		d.once("a book has at most %d pages, not %d", maxPages, len(pages))
		pages = pages[:maxPages]
	}
	b = book{blocks: link.Blocks{}, pages: map[wire.ID]byte{}}
	w := wire.Book{Turn: v.Turn, Open: byte(min(max(v.Open, 0), len(pages)-1))}
	if v.Stay {
		w.Flags = wire.Stay
	}
	if v.App {
		w.Flags |= wire.Running
	}
	for _, p := range pages {
		id, err := add(b.blocks, d.page(p, b.blocks).Bytes())
		if err != nil { // maxItems fit in a block
			d.once("page %d: %v", p.Name, err)
			return book{}, false
		}
		b.pages[id] = p.Name
		w.Pages = append(w.Pages, id)
	}
	if len(v.Keys) > 0 {
		w.Keys, _ = add(b.blocks, d.keys(v.Keys).Bytes())
	}
	b.id, _ = add(b.blocks, w.Bytes())
	return b, true
}

// units gives a time in the unit of package wire, 1 at the least.
func units(t time.Duration) byte { return byte(min(max((t+unit/2)/unit, 1), 255)) }

func millis(v float64) time.Duration { return time.Duration(v * float64(time.Millisecond)) }

func (d *drawer) page(v view.Page, blocks link.Blocks) wire.Page {
	l := d.r.Layout
	p := wire.Page{Name: v.Name, Hold: units(millis(l.Gestures.LongPress)), HoldFrom: units(millis(l.Gestures.HoldFrom)), Lap: units(view.RunningLap),
		BlinkOn: units(millis(l.Blink.On)), BlinkOff: units(millis(l.Blink.Off)), Bar: view.TitleHeight, Top: uint16(max(0, v.Top))}
	where := "page " + strconv.Itoa(int(v.Name))
	if v.Title != "" {
		p.Title = d.face(where+", title", d.title(v.Title), blocks)
	}
	if v.Gamepad || v.Sideways {
		p.Bar = 0
	}
	put := func(i wire.Item, h int) {
		if i.Face != 0 {
			p.Items = append(p.Items, i)
			p.Height = max(p.Height, i.Y+uint16(h))
		}
	}
	if v.Pad {
		put(wire.Item{Face: d.face(where+", pad", trackpad(), blocks), Motion: wire.Pad, Ring: padEdge}, padSize)
		put(wire.Item{Face: d.face(where+", hints", d.hints(padHints, view.BookWidth, hintsH), blocks), Y: padSize}, hintsH)
		return p
	}
	for n, i := range v.Items {
		if n == maxItems {
			d.once("%s has at most %d items, not %d", where, maxItems, len(v.Items))
			break
		}
		if i.X < 0 || i.Y < 0 || i.W <= 0 || i.H <= 0 || i.W > view.BookWidth || i.H > view.BookHeight || i.Y+i.H > math.MaxUint16 || i.X+i.W > view.BookWidth {
			d.once("%s, item %d is not on the screen", where, i.ID)
			continue
		}
		where := where + ", item " + strconv.Itoa(int(i.ID))
		put(d.item(where, i, v, blocks), i.H)
		if i.Stick != 0 {
			knob := min(i.W, i.H) - 4
			if i.Stick == view.ThumbStick {
				knob = i.W / 4
			}
			put(wire.Item{Face: d.face(where+", knob", d.knob(knob), blocks), X: uint16(i.X + (i.W-knob)/2), Y: uint16(i.Y + (i.H-knob)/2),
				Motion: map[view.Stick]wire.Motion{view.TiltX: wire.LevelX, view.TiltY: wire.LevelY, view.ThumbStick: wire.Thumb}[i.Stick], Ring: byte(i.Reach)}, knob)
		}
	}
	return p
}

// item draws an item. Its Face is 0 if tally cannot draw it.
func (d *drawer) item(where string, v view.Item, on view.Page, blocks link.Blocks) wire.Item {
	out := wire.Item{X: uint16(v.X), Y: uint16(v.Y), Touch: v.ID}
	var still drawing // nothing else of it moves
	switch {
	case v.Stick == view.ThumbStick:
		still = svg(v.W, v.H, pad(0, 0, v.W)+dotted(float64(v.W)/2, float64(v.H)/2, float64(v.Reach)))
	case v.Stick != 0:
		still = svg(v.W, v.H, bar(0, 0, v.W, v.H))
	case len(v.Hints) > 0:
		still = turned(d.hints(v.Hints, v.H, v.W))
	case v.Color != "":
		still = turned(d.button(v, false))
		out.Alt = d.face(where, turned(d.button(v, true)), blocks)
	case v.Cap != "" && on.Sideways:
		v.W, v.H = v.H, v.W
		still = turned(d.cap(v))
	case v.Cap != "":
		still = d.cap(v)
	}
	if still.svg != "" {
		out.Face = d.face(where, still, blocks)
		if on.Gamepad {
			out.Motion = wire.Held
		}
		return out
	}
	var draw func(ring) drawing
	if v.Step != nil {
		draw = func(ring ring) drawing { return d.step(*v.Step, v.W, v.H, ring) }
	} else {
		v.Face = d.plain(where, v)
		draw = func(ring ring) drawing { return d.key(v.Face, v.W, v.H, ring) }
	}
	out.Face = d.face(where, draw(noRing), blocks)
	if out.Face == 0 {
		return out
	}
	if v.InView {
		out.Motion |= wire.InView
	}
	alt := func(g drawing, m wire.Motion) {
		if out.Alt == 0 {
			if out.Alt = d.face(where, g, blocks); out.Alt != 0 {
				out.Motion |= m
			}
		}
	}
	grows := func(r ring, m wire.Motion) {
		if alt(draw(r), m); out.Track == 0 {
			r.part = start
			out.Track = d.face(where, draw(r), blocks)
		}
	}
	if v.Running {
		grows(lapRing, wire.Lap)
		out.Ring = v.Ring
	}
	if v.Hold {
		grows(holdRing, 0)
		out.Motion |= wire.Holdable // also with the ring of Running
	}
	if v.Step == nil && v.Face.Blinks() {
		alt(d.key(v.Face.BlinkOff(), v.W, v.H, noRing), wire.Blink)
	}
	return out
}

// plain gives the face of an item with no part that the player cannot
// draw: a picture, or an accent that needs a clip.
func (d *drawer) plain(where string, v view.Item) view.Face {
	f := v.Face
	f.Hold = 0
	if f.HasBackground || f.Icon != nil && f.Icon.Image != "" {
		d.once("%s has no picture, because a player shows only shapes", where)
		f.HasBackground, f.Background = false, view.Background{}
		if f.Icon != nil && f.Icon.Image != "" {
			f.Icon = nil
		}
	}
	if f.Accent != "" {
		if err := d.draw(d.key(f, v.W, v.H, noRing)).err; err != nil {
			d.once("%s has no accent: %v", where, err)
			f.Accent = ""
		}
	}
	return f
}

// face draws a face into the blocks of a book. It gives 0 and logs once if
// that is not possible.
func (d *drawer) face(where string, g drawing, blocks link.Blocks) wire.ID {
	f := d.draw(g)
	if f.err != nil {
		d.once("%s is left out: %v", where, f.err)
		return 0
	}
	for id, b := range f.blocks {
		blocks[id] = b
	}
	return f.id
}

// draw gives the blocks of a drawing, from the cache if they are there.
func (d *drawer) draw(g drawing) drawn {
	f, ok := d.cache[g]
	if !ok {
		f = drawn{blocks: link.Blocks{}}
		f.id, f.err = d.shapes(g, f.blocks)
		d.cache[g] = f
	}
	return f
}

func (d *drawer) shapes(g drawing, blocks link.Blocks) (wire.ID, error) {
	ps, err := d.v.Vectors(g.svg, 1)
	if err != nil {
		return 0, err
	}
	// The screen is black, so a black shape at the back shows nothing.
	for len(ps) > 0 && ps[0].R|ps[0].G|ps[0].B == 0 {
		ps = ps[1:]
	}
	if len(ps) > 255 {
		return 0, fmt.Errorf("%d shapes are too many", len(ps))
	}
	f := wire.Face{Width: uint16(g.w), Height: uint16(g.h)}
	for _, p := range ps {
		id, err := add(blocks, []byte(p.Shape))
		if err != nil {
			return 0, err
		}
		x, y := p.X+g.x, p.Y+g.y
		if x != int(int16(x)) || y != int(int16(y)) {
			return 0, fmt.Errorf("a shape at %d %d is too far away", x, y)
		}
		f.Shapes = append(f.Shapes, wire.Placed{Shape: id, X: int16(x), Y: int16(y), Color: p.RGB565(), Alpha: p.Alpha})
	}
	return add(blocks, f.Bytes())
}

func (d *drawer) keys(keys []view.HardKey) wire.Keys {
	var out wire.Keys
	for n, k := range keys {
		if n == 255 {
			d.once("a book has at most 255 hard keys, not %d", len(keys))
			break
		}
		w := wire.Key{Code: k.Code, Hold: units(millis(d.r.Layout.Gestures.LongPress))}
		for flag, on := range map[wire.KeyFlags]bool{wire.KeyShort: k.Short, wire.KeyLong: k.Long, wire.KeyRepeats: k.Repeats, wire.KeyHeld: k.Held} {
			if on {
				w.Flags |= flag
			}
		}
		if s := k.Signal; s != nil {
			protocol, ok := map[string]wire.Protocol{"sky": wire.IRSky, "sony": wire.IRSony}[s.Protocol]
			if ok {
				w.Protocol, w.Frames, w.Signal = protocol, byte(min(max(s.Frames, 1), 255)), s.Code
			} else {
				d.once("hard key %d: no infrared protocol %q", k.Code, s.Protocol)
			}
		}
		out = append(out, w)
	}
	return out
}
