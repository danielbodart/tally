package playertest

import (
	"fmt"
	"image"
	"strings"

	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/view"
)

// The screen of the player, in px.
const Width, Height = view.BookWidth, view.BookHeight

// Draw gives the screen with a page of the book that shows, scrolled down
// by scroll px. alt shows the second face of each item that has one, as in
// the off phase of a blink or at the end of a ring.
func (p *Player) Draw(ras *raster.Rasterizer, page, scroll int, alt bool) (*image.NRGBA, error) {
	pages, _ := p.Shown()
	if page >= len(pages) {
		return nil, fmt.Errorf("playertest: no page %d of %d", page, len(pages))
	}
	pg := pages[page]
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`, Width, Height, Width, Height)
	rect := func(x, y, w, h, r int, fill string) {
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="%d" fill="%s"/>`, x, y, w, h, r, fill)
	}
	rect(0, 0, Width, Height, 0, "#000000")
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, i := range pg.Items {
		id := i.Face
		if alt && i.Alt != 0 {
			id = i.Alt
		}
		p.face(&b, id, int(i.X), int(i.Y)-scroll)
	}
	bar := Height - int(pg.Bar)
	rect(0, bar, Width, int(pg.Bar), 0, "#000000")
	p.face(&b, pg.Title, 0, bar)
	for i := range pages {
		if len(pages) > 1 {
			fill := "#4A4D54"
			if i == page {
				fill = "#F4F4F5"
			}
			rect(230-(len(pages)-i)*14, bar+10, 7, 7, 3, fill)
		}
	}
	b.WriteString("</svg>")
	return ras.Rasterize(b.String(), 1)
}

func (p *Player) face(b *strings.Builder, id wire.ID, x, y int) {
	f, err := wire.ParseFace(p.blocks[id])
	if err != nil {
		return
	}
	for _, s := range f.Shapes {
		fmt.Fprintf(b, `<g transform="translate(%g %g)"><path d="%s" fill="#%02X%02X%02X" fill-opacity="%.3f"/></g>`,
			float64(x)+float64(s.X)/raster.VectorUnit, float64(y)+float64(s.Y)/raster.VectorUnit, path(p.blocks[s.Shape]),
			int(s.Color>>11)*255/31, int(s.Color>>5&63)*255/63, int(s.Color&31)*255/31, float64(s.Alpha)/255)
	}
}

// path gives the path data of a raster.Shape.
func path(shape []byte) string {
	var b strings.Builder
	x, y := 0, 0
	for len(shape) > 0 {
		verb, wide, n := shape[0]>>6, shape[0]&0x20 != 0, int(shape[0]&31)+1
		shape = shape[1:]
		next := func() int {
			v := int(int8(shape[0]))
			if wide {
				v = int(int16(uint16(shape[0]) | uint16(shape[1])<<8))
				shape = shape[1:]
			}
			shape = shape[1:]
			return v
		}
		for range n {
			if verb == 0 && b.Len() > 0 {
				b.WriteByte('Z')
			}
			b.WriteByte("MLQC"[verb])
			for range max(1, verb) {
				x += next()
				y += next()
				fmt.Fprintf(&b, "%g %g ", float64(x)/raster.VectorUnit, float64(y)/raster.VectorUnit)
			}
		}
	}
	return b.String() + "Z"
}
