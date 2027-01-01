package player

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

type rig struct {
	*drawer
	t     *testing.T
	lines []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	m, err := textwidth.New()
	if err != nil {
		t.Fatal(err)
	}
	ras, err := raster.New()
	if err != nil {
		t.Fatal(err)
	}
	l := theme.Defaults()
	l.Key.LiveStyle, l.Key.LiveDot = theme.LiveOutline, true
	l.Colors.Active, l.Colors.Running = "#FFFFFF", "#F0962E"
	r := &rig{t: t}
	r.drawer = newDrawer(render.Renderer{M: m, Layout: l}, ras, func(s string) { r.lines = append(r.lines, s) })
	return r
}

// one draws a book of one page, and gives the page and the blocks.
func (r *rig) one(p view.Page) (wire.Page, book) {
	r.t.Helper()
	b, ok := r.book(view.Book{Pages: []view.Page{p}})
	if !ok {
		r.t.Fatalf("no book: %q", r.lines)
	}
	w, err := wire.ParseBook(b.blocks[b.id])
	if err != nil {
		r.t.Fatal(err)
	}
	pg, err := wire.ParsePage(b.blocks[w.Pages[0]])
	if err != nil {
		r.t.Fatal(err)
	}
	return pg, b
}

func (r *rig) placed(b book, id wire.ID) []wire.Placed {
	r.t.Helper()
	f, err := wire.ParseFace(b.blocks[id])
	if err != nil {
		r.t.Fatal(err)
	}
	return f.Shapes
}

func key(f view.Face) view.Item { return view.Item{ID: 1, W: 120, H: 120, Face: f} }

func TestMotions(t *testing.T) {
	sky, _ := theme.IconOf("sky")
	runs := view.Face{Icon: &sky, Sub: view.RunningWord, Tone: theme.RunningTone}
	blink := runs
	blink.Blink = true
	failed := blink
	failed.Warn = true
	live := runs // a press runs on after its device is live
	live.Sub, live.Tone = "LIVE", "active"
	amber := rgb("#F0962E")
	for _, c := range []struct {
		name string
		item view.Item
		want wire.Motion
		ring uint16 // the colour of the last shape of Alt, or 0
	}{
		{"still", key(runs), 0, 0},
		{"running", view.Item{W: 120, H: 120, Face: runs, Running: true}, wire.Lap, amber},
		{"running while it is live", view.Item{W: 120, H: 120, Face: live, Running: true}, wire.Lap, amber},
		{"hold", view.Item{W: 120, H: 120, Face: runs, Hold: true}, wire.Holdable, rgb(theme.Amber)},
		{"blink", key(blink), wire.Blink, 0},
		{"a failure does not blink", key(failed), 0, 0},
		{"running before hold", view.Item{W: 120, H: 120, Face: blink, Running: true, Hold: true}, wire.Lap | wire.Holdable, amber},
		{"hold before blink", view.Item{W: 120, H: 120, Face: blink, Hold: true}, wire.Holdable, rgb(theme.Amber)},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			p, b := r.one(view.Page{Items: []view.Item{c.item}})
			i := p.Items[0]
			if i.Motion != c.want || (i.Alt != 0) != (c.want != 0) || i.Alt == i.Face || (i.Track != 0) != (c.ring != 0) {
				t.Fatalf("motion %b, alt %x of face %x; want motion %b", i.Motion, i.Alt, i.Face, c.want)
			}
			if c.ring != 0 {
				if s := r.placed(b, i.Alt); s[len(s)-1].Color != c.ring {
					t.Errorf("ring %04x, want %04x", s[len(s)-1].Color, c.ring)
				}
				if i.Track == i.Face || i.Track == i.Alt {
					t.Errorf("the track %x is the face %x or the full ring %x", i.Track, i.Face, i.Alt)
				}
			}
			if len(r.lines) > 0 {
				t.Errorf("log %q", r.lines)
			}
		})
	}
}

// A wide item has a wide edge, and the same words and icon in its middle.
func TestAWideItem(t *testing.T) {
	sky, _ := theme.IconOf("sky")
	f := view.Face{Icon: &sky, Sub: "LIVE", Tone: "active"}
	r := newRig(t)
	shapes := func(w int) []wire.Placed {
		p, b := r.one(view.Page{Items: []view.Item{{W: w, H: 120, Face: f, Running: true}}})
		for _, id := range []wire.ID{p.Items[0].Face, p.Items[0].Alt} {
			if f, err := wire.ParseFace(b.blocks[id]); err != nil || int(f.Width) != w || f.Height != 120 {
				t.Errorf("a face of %d x %d px, want %d x 120: %v", f.Width, f.Height, w, err)
			}
		}
		return r.placed(b, p.Items[0].Face)
	}
	square, wide := shapes(120), shapes(240)
	if len(wide) != len(square) {
		t.Fatalf("%d shapes, want %d", len(wide), len(square))
	}
	// The key and its edge come first. All after them is in the middle.
	for i := range square {
		if move := int(wide[i].X - square[i].X); i >= 2 && (move < 59*raster.VectorUnit || move > 61*raster.VectorUnit) {
			t.Errorf("shape %d moves by %d units", i, move)
		}
	}
	if len(r.lines) > 0 {
		t.Errorf("log %q", r.lines)
	}
}

func rgb(hex string) uint16 {
	v := func(i int) uint8 {
		n := strings.IndexByte("0123456789ABCDEF", hex[i])
		return uint8(n*16 + strings.IndexByte("0123456789ABCDEF", hex[i+1]))
	}
	return raster.Placed{R: v(1), G: v(3), B: v(5)}.RGB565()
}

func TestColoursAreTheNearest(t *testing.T) {
	for _, c := range []struct {
		r, g, b uint8
		want    uint16
	}{{0, 0, 0, 0}, {255, 255, 255, 0xffff}, {0x26, 0x28, 0x2C, 5<<11 | 10<<5 | 5}, {4, 2, 5, 0<<11 | 0<<5 | 1}} {
		if got := (raster.Placed{R: c.r, G: c.g, B: c.b}).RGB565(); got != c.want {
			t.Errorf("%d %d %d: %04x, want %04x", c.r, c.g, c.b, got, c.want)
		}
	}
}

// What a player cannot draw goes, and the rest of the book stays.
func TestPartsThatCannotGo(t *testing.T) {
	const png = "data:image/png;base64,iVBORw0KGgo="
	label := view.Face{Label: "Movie", Tone: "idle"}
	icon, cover, accent := label, label, label
	icon.Icon = &theme.Icon{Image: png}
	cover.HasBackground, cover.Background = true, view.Background{Image: png}
	accent.Accent, accent.Tone = "#FF0000", "on"
	for _, c := range []struct {
		name string
		face view.Face
		clip bool
	}{{"a picture as icon", icon, false}, {"a cover", cover, false}, {"a bar in a clip", accent, true}} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.clip {
				r.r.Layout.Colors = theme.Colors{Preset: "colours"}
				r.r.Layout.Key.LiveStyle = ""
			}
			page := view.Page{Name: 4, Items: []view.Item{key(c.face), {ID: 2, Y: 120, W: 120, H: 120, Face: label}}}
			for range 2 {
				if p, b := r.one(page); len(p.Items) != 2 || len(r.placed(b, p.Items[0].Face)) < 5 {
					t.Errorf("page %+v", p)
				}
			}
			if len(r.lines) != 1 || !strings.Contains(r.lines[0], "page 4, item 1") {
				t.Errorf("log %q, want one line", r.lines)
			}
		})
	}
}

// refuse is a Vectors that cannot draw some text: it gives an error, or a
// shape if there is one.
type refuse struct {
	good  Vectors
	word  string
	shape raster.Shape
}

func (v refuse) Vectors(svg string, scale float64) ([]raster.Placed, error) {
	switch {
	case !strings.Contains(svg, v.word):
		return v.good.Vectors(svg, scale)
	case v.shape != "":
		return []raster.Placed{{Shape: v.shape, R: 255}}, nil
	}
	return nil, errors.New("no")
}

func TestItemThatCannotBeDrawnIsLeftOut(t *testing.T) {
	for _, shape := range []raster.Shape{"", raster.Shape(make([]byte, wire.MaxBlock+1))} {
		r := newRig(t)
		r.v = refuse{r.v, ">B<", shape}
		page := view.Page{Items: []view.Item{{ID: 1, W: 60, H: 58, Cap: "A"}, {ID: 2, X: 60, W: 60, H: 58, Cap: "B"}, {ID: 3, X: 200, W: 60, H: 58, Cap: "C"}}}
		for range 2 {
			if p, _ := r.one(page); len(p.Items) != 1 || p.Items[0].Touch != 1 {
				t.Errorf("items %+v", p.Items)
			}
		}
		if len(r.lines) != 2 {
			t.Errorf("log %q, want one line for each item that is not there", r.lines)
		}
	}
}

func TestPages(t *testing.T) {
	r := newRig(t)
	p, b := r.one(view.Page{Name: 9, Title: "Sky & <more>", Items: []view.Item{{ID: 1, W: 60, H: 58, Cap: "<", Dim: true}, {ID: 2, Y: 580, W: 60, H: 58, Cap: "&"}}})
	if p.Name != 9 || p.Height != 638 || p.Bar != 26 || p.Hold != 25 || p.BlinkOn != 25 || p.BlinkOff != 25 || p.Title == 0 {
		t.Errorf("page %+v", p)
	}
	if name := b.pages[wire.IDOf(p.Bytes())]; name != 9 {
		t.Errorf("name %d of the page id", name)
	}
	p, _ = r.one(view.Page{Name: 2, Title: "Trackpad", Pad: true})
	if len(p.Items) != 1 || p.Items[0].Motion != wire.Pad || p.Items[0].Ring != padEdge || p.Height != view.BookHeight || p.Bar != 0 || p.Title != 0 {
		t.Errorf("trackpad %+v", p)
	}
	p, _ = r.one(view.Page{Name: 2, Title: "Gamepad", Gamepad: true, Items: []view.Item{{X: 20, Y: 10, W: 100, H: 100, Stick: view.ThumbStick, Reach: 31}, {X: 120, Y: 10, W: 20, H: 100, Stick: view.TiltY, Reach: 39},
		{ID: 7, Y: 160, W: 48, H: 48, Cap: "A", Color: "#43A047"}, {Y: 210, W: 100, H: 60, Hints: padHints}}})
	if len(p.Items) != 6 || p.Bar != 0 || p.Items[0].Motion != wire.Held || p.Items[4].Motion != wire.Held || p.Items[4].Touch != 7 || p.Items[4].Alt == 0 {
		t.Errorf("gamepad %+v", p)
	}
	if k := p.Items[1]; k.Motion != wire.Thumb || k.X != 57 || k.Y != 47 || k.Ring != 31 {
		t.Errorf("gamepad %+v", p)
	}
	if k := p.Items[3]; k.Motion != wire.LevelY || k.X != 122 || k.Y != 52 || k.Ring != 39 {
		t.Errorf("gamepad %+v", p)
	}
	if _, ok := r.book(view.Book{}); ok {
		t.Error("a book with no page")
	}
	many, _ := r.book(view.Book{Open: 99, Pages: make([]view.Page, 9)})
	if w, err := wire.ParseBook(many.blocks[many.id]); err != nil || len(w.Pages) != 8 || w.Open != 7 {
		t.Errorf("9 pages give %+v, %v", w, err)
	}
	if len(r.lines) != 1 {
		t.Errorf("log %q", r.lines)
	}
}

// An item and a hard key use the gesture times of the theme.
func TestTheTimesOfTheTheme(t *testing.T) {
	r := newRig(t)
	r.r.Layout.Gestures.LongPress, r.r.Layout.Gestures.HoldFrom = 800, 300
	if p, _ := r.one(view.Page{Name: 1}); p.Hold != 40 || p.HoldFrom != 15 || p.Lap != 50 {
		t.Errorf("page %+v", p)
	}
	if k := r.keys([]view.HardKey{{Code: 1, Long: true}}); k[0].Hold != 40 {
		t.Errorf("hard key %+v", k)
	}
}

func TestHardKeys(t *testing.T) {
	r := newRig(t)
	got := r.keys([]view.HardKey{
		{Code: 116, Long: true},
		{Code: 103, Short: true, Repeats: true, Signal: &view.Signal{Protocol: "sky", Code: 0x81658, Frames: 3}},
		{Code: 115, Short: true, Long: true, Signal: &view.Signal{Protocol: "sony", Code: 0x12}},
		{Code: 1, Short: true, Signal: &view.Signal{Protocol: "nec", Code: 1}},
	})
	want := wire.Keys{
		{Code: 116, Flags: wire.KeyLong, Hold: 25},
		{Code: 103, Flags: wire.KeyShort | wire.KeyRepeats, Hold: 25, Protocol: wire.IRSky, Frames: 3, Signal: 0x81658},
		{Code: 115, Flags: wire.KeyShort | wire.KeyLong, Hold: 25, Protocol: wire.IRSony, Frames: 1, Signal: 0x12},
		{Code: 1, Flags: wire.KeyShort, Hold: 25},
	}
	if !slices.Equal(got, want) {
		t.Errorf("keys %+v, want %+v", got, want)
	}
	if len(r.lines) != 1 {
		t.Errorf("log %q", r.lines)
	}
}

// A second drawing of the same book draws nothing.
func TestDrawingsStay(t *testing.T) {
	r := newRig(t)
	page := view.Page{Title: "Sources", Items: []view.Item{key(view.Face{Label: "Movie"})}}
	_, first := r.one(page)
	r.v = refuse{r.v, "", ""}
	if _, second := r.one(page); second.id != first.id {
		t.Errorf("book %x, then %x", first.id, second.id)
	}
}
