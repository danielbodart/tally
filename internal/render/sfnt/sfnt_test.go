package sfnt

import (
	"testing"

	"github.com/danielbodart/tally/internal/fonts"
)

func font(t *testing.T, w int) *Font {
	t.Helper()
	b, ok := fonts.TTF(w)
	if !ok {
		t.Fatal("no font")
	}
	f, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// The pair A, Y is in the second kern lookup, an extension lookup.
func TestShapeKernsAsHarfBuzz(t *testing.T) {
	f := font(t, 600)
	gs := f.Shape("AY")
	a := f.GlyphIndex('A')
	if gs[0].ID != a || gs[0].XAdvance != f.Advance(a)-60 {
		t.Errorf("A: got %+v, want advance %d", gs[0], f.Advance(a)-60)
	}
	if gs[1].Cluster != 1 {
		t.Errorf("Y cluster %d", gs[1].Cluster)
	}
}

type counter struct{ moves, closes, segs int }

func (c *counter) MoveTo(x, y float32)         { c.moves++ }
func (c *counter) LineTo(x, y float32)         { c.segs++ }
func (c *counter) QuadTo(x1, y1, x, y float32) { c.segs++ }
func (c *counter) Close()                      { c.closes++ }

func TestOutlines(t *testing.T) {
	f := font(t, 700)
	for _, r := range "AOé" {
		var c counter
		if !f.Outline(f.GlyphIndex(r), &c) || c.moves == 0 || c.moves != c.closes || c.segs < 3 {
			t.Errorf("%q: %+v", r, c)
		}
	}
	var c counter
	if f.Outline(f.GlyphIndex(' '), &c) {
		t.Error("space has an outline")
	}
}
