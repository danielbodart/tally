package player

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The parts that only a player has: small keys, the title of a page and
// the trackpad.

const (
	capGap    = 1.5
	capRadius = 7.0
	// capText is the size of the text of a small key to its height. dimText
	// is how much smaller it is on a dim key.
	capText, dimText = 0.48, 0.7
	// capPad is the least space from the text to the sides of a small key.
	capPad = 4.0
	weight = 600

	padSize, hintsH = view.BookWidth, view.BookHeight - view.TitleHeight - view.BookWidth
	padRadius       = 14.0
	padColor        = theme.Ground
	dotColor        = "#33363C"
)

func n(v float64) string { return jsfmt.N(v) }

func svg(w, h int, body string) drawing {
	ws, hs := n(float64(w)), n(float64(h))
	return drawing{w: w, h: h, svg: `<svg xmlns="http://www.w3.org/2000/svg" width="` + ws + `" height="` + hs +
		`" viewBox="0 0 ` + ws + ` ` + hs + `">` + body + `</svg>`}
}

func rect(x, y, w, h, r float64, paint string) string {
	return `<rect x="` + n(x) + `" y="` + n(y) + `" width="` + n(w) + `" height="` + n(h) + `" rx="` + n(r) + `" ` + paint + `/>`
}

func fill(color string) string { return `fill="` + color + `"` }

var escaper = strings.NewReplacer("&", "&#38;", "<", "&#60;", ">", "&#62;", `"`, "&#34;", "'", "&#39;")

func text(s string, x, y, size, spacing float64, weight int, color string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return `<text x="` + n(x) + `" y="` + n(y) + `" font-family="` + theme.FontFamily + `" font-size="` + n(size) +
		`" font-weight="` + n(float64(weight)) + `" letter-spacing="` + n(spacing) + `" fill="` + color + `">` + escaper.Replace(s) + `</text>`
}

func (d *drawer) centred(s string, x, y, size float64, weight int, color string) string {
	return text(s, x-d.r.M.Width(s, size, weight, 0)/2, y, size, 0, weight, color)
}

// ring is the ring of a picture: the faint track, and the part of the ring over
// it. The player gets the start and the whole ring, and shows the part that it
// needs.
type ring struct {
	part float64 // 0 is no ring
	tone string  // "" is the colour of a hold
}

// start is a ring that begins: only the track and the round end of the line.
const start = 0.0001

var (
	noRing   = ring{}
	holdRing = ring{part: 1}                          // it grows while a finger holds the item
	lapRing  = ring{part: 1, tone: theme.RunningTone} // it goes round what runs
)

// key draws a face as the deck does, on w x h px. It can be wider than it is
// high.
func (d *drawer) key(f view.Face, w, h int, ring ring) drawing {
	f.Hold, f.RingTone = ring.part, ring.tone
	fw, fh := max(1, w-2*inset), max(1, min(w, h)-2*inset)
	return drawing{svg: d.r.WideFace(f, fw, fh), w: w, h: h, x: (w - fw) * raster.VectorUnit / 2, y: (h - fh) * raster.VectorUnit / 2}
}

// step draws a row of the work queue.
func (d *drawer) step(s view.StepRow, w, h int, ring ring) drawing {
	const at = inset * raster.VectorUnit
	return drawing{svg: d.r.Step(s, max(1, w-2*inset), max(1, h-2*inset), ring.part), w: w, h: h, x: at, y: at}
}

// cap draws a small key with a text. turned is for a player that a person
// holds with its top to the right.
func (d *drawer) cap(v view.Item, turned bool) drawing {
	at := func(w, h int, body string) drawing { return svg(w, h, body) }
	if turned {
		v.W, v.H = v.H, v.W
		at = func(w, h int, body string) drawing {
			return svg(h, w, `<g transform="matrix(0 -1 1 0 0 `+n(float64(w))+`)">`+body+`</g>`)
		}
	}
	idle, _ := d.r.Layout.Colors.Tone("idle")
	bg, ink := idle.BG, idle.Label
	w, h := float64(v.W), float64(v.H)
	size := math.Round(h * capText)
	if v.Dim {
		dim, _ := d.r.Layout.Colors.Tone("dim")
		bg, ink = dim.BG, idle.Sub
		size = math.Round(size * dimText)
	}
	if tw, room := d.r.M.Width(v.Cap, size, weight, 0), w-2*(capGap+capPad); tw > room {
		size = max(1, math.Floor(size*room/tw*2)/2)
	}
	body := rect(capGap, capGap, w-2*capGap, h-2*capGap, capRadius, fill(bg)) +
		d.centred(v.Cap, w/2, h/2+size*0.35, size, weight, ink)
	return at(v.W, v.H, body)
}

// title draws the words at the bottom of the screen.
func (d *drawer) title(s string) drawing {
	return drawing{svg: TitleSVG(d.quiet(), s), w: view.BookWidth, h: view.TitleHeight}
}

// TitleSVG gives the picture of a title in a colour.
func TitleSVG(color, s string) string {
	return svg(view.BookWidth, view.TitleHeight, text(strings.ToUpper(s), 8, 19, 17, 1, weight, color)).svg
}

// quiet is the colour of the words that are only a help.
func (d *drawer) quiet() string {
	idle, _ := d.r.Layout.Colors.Tone("idle")
	return idle.Sub
}

func (d *drawer) pad() drawing { return drawing{svg: PadSVG(), w: padSize, h: padSize} }

// PadSVG gives the picture of a trackpad.
func PadSVG() string {
	body := rect(inset, inset, padSize-2*inset, padSize-2*inset, padRadius, fill(padColor))
	for y := 24.0; y < padSize; y += 24 {
		for x := 24.0; x < padSize; x += 24 {
			body += rect(x-1, y-1, 2, 2, 1, fill(dotColor))
		}
	}
	return svg(padSize, padSize, body).svg
}

func (d *drawer) hints() drawing {
	idle, _ := d.r.Layout.Colors.Tone("idle")
	body := ""
	for i, h := range [][2]string{{"Tap", "left"}, {"Hold", "right"}, {"2 fingers", "scroll"}} {
		x := 40 + 80*float64(i)
		body += d.centred(h[0], x, 23, 17, 600, idle.Label) + d.centred(h[1], x, 41, 15, 500, d.quiet())
	}
	return svg(view.BookWidth, hintsH, body)
}
