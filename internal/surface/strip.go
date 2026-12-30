package surface

import (
	"bytes"
	"image"
	"math"
	"strconv"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/look/jpeg444"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/theme"
)

// The panels of the strip go to the deck as one image: the panels that
// changed, from the first to the last. A panel between them that did
// not change shows its pixels again. So all the panels of a frame
// change at the same time.
//
// A panel in a slide is two images: the view that goes out and the view
// that comes in, moved by the same number of pixels. The sender keeps
// the last images of each panel, so a frame of a slide only moves pixels
// and encodes one JPEG.

// panelPixels keeps the pixels of one panel: what the deck shows, and
// the last images of the rasterizer, by their SVG.
type panelPixels struct {
	shown *image.NRGBA
	cache [3]rastered
	at    int
}

type rastered struct {
	svg string
	img *image.NRGBA
}

// image gives the pixels of an SVG, from the cache if it is there.
func (p *panelPixels) image(rs render.Rasterizer, svg string) (*image.NRGBA, error) {
	for _, c := range p.cache {
		if c.img != nil && c.svg == svg {
			return c.img, nil
		}
	}
	img, err := rs.Rasterize(svg, 1)
	if err != nil {
		return nil, err
	}
	p.cache[p.at] = rastered{svg, img}
	p.at = (p.at + 1) % len(p.cache)
	return img, nil
}

// sendStrip sends the panels that the deck does not show yet, as one
// image. A drawing error is logged and the deck keeps the image of that
// panel; a write error is the error.
func (s *Surface) sendStrip(d Deck) error {
	s.mu.Lock()
	r := s.r
	var todo [config.DialCount]bool
	var views [config.DialCount]slot
	for i := range config.DialCount {
		if sl := s.slots[config.KeyCount+i]; sl.has && sl.gen != sl.sent {
			todo[i], views[i] = true, sl
		}
	}
	s.mu.Unlock()

	var imgs [config.DialCount]*image.NRGBA
	var shown [config.DialCount]string
	lo, hi := -1, -1
	for i := range config.DialCount {
		if !todo[i] {
			continue
		}
		shown[i] = views[i].svg
		sig, img, err := s.panelImage(r, i, views[i])
		if err != nil {
			s.log("cannot draw " + name(config.KeyCount+i) + ": " + err.Error())
			continue
		}
		if sig == views[i].svg {
			continue // the deck shows it
		}
		imgs[i], shown[i] = img, sig
		if lo < 0 {
			lo = i
		}
		hi = i
	}
	if lo >= 0 {
		seg, h := theme.LCD().Segment, theme.LCD().Height
		dst := image.NewNRGBA(image.Rect(0, 0, (hi-lo+1)*seg, h))
		for i := lo; i <= hi; i++ {
			src := imgs[i]
			if src == nil {
				src = s.pix[i].shown
			}
			if src != nil {
				paste(dst, (i-lo)*seg, 0, seg, src)
			}
		}
		var b bytes.Buffer
		if err := jpeg444.Encode(&b, dst); err != nil {
			s.log("cannot draw the strip: " + err.Error())
			return nil
		}
		if err := d.SetStripJPEG(image.Rect(lo*seg, 0, (hi+1)*seg, h), b.Bytes()); err != nil {
			return err
		}
		for i := lo; i <= hi; i++ {
			if imgs[i] != nil {
				s.pix[i].shown = imgs[i]
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deck == d {
		for i := range config.DialCount {
			if todo[i] {
				sl := &s.slots[config.KeyCount+i]
				sl.sent, sl.svg = views[i].gen, shown[i]
			}
		}
	}
	return nil
}

// panelImage gives the pixels of panel i and their key: the SVG, or for
// a slide the two SVGs and the place of the slide in pixels.
func (s *Surface) panelImage(r render.Renderer, i int, sl slot) (string, *image.NRGBA, error) {
	p := &s.pix[i]
	to := r.Panel(sl.panel)
	if !sl.slide.on {
		img, err := p.image(s.rs, to)
		return to, img, err
	}
	from := r.Panel(sl.slide.from)
	h := theme.LCD().Height
	off := int(math.Round(max(0, min(1, sl.slide.shift)) * float64(h)))
	dir := 1
	if sl.slide.dir < 0 {
		dir = -1
	}
	sig := from + "\x00" + to + "\x00" + strconv.Itoa(off*dir)
	in, err := p.image(s.rs, to)
	if err != nil {
		return "", nil, err
	}
	out, err := p.image(s.rs, from)
	if err != nil {
		return "", nil, err
	}
	seg := theme.LCD().Segment
	img := image.NewNRGBA(image.Rect(0, 0, seg, h))
	// Dir 1: the old view goes up and the new view comes from below.
	paste(img, 0, -off*dir, seg, out)
	paste(img, 0, (h-off)*dir, seg, in)
	return sig, img, nil
}

// paste copies src into dst at x, y, at most w pixels wide. The rows
// outside dst are cut.
func paste(dst *image.NRGBA, x, y, w int, src *image.NRGBA) {
	b := src.Bounds()
	w = min(w, b.Dx(), dst.Bounds().Dx()-x)
	if w <= 0 {
		return
	}
	for sy := 0; sy < b.Dy(); sy++ {
		dy := y + sy
		if dy < 0 || dy >= dst.Bounds().Dy() {
			continue
		}
		so := src.PixOffset(b.Min.X, b.Min.Y+sy)
		do := dst.PixOffset(x, dy)
		copy(dst.Pix[do:do+4*w], src.Pix[so:so+4*w])
	}
}
