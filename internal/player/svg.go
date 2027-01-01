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
	// buttonText is the size of the letter of a gamepad button to its
	// shorter side.
	buttonText = 0.66
	weight     = 600

	padSize, hintsH = view.BookWidth, view.BookHeight - view.TitleHeight - view.BookWidth
	padRadius       = 14.0
	padColor        = theme.Ground
	dotColor        = "#33363C"
	knobColor       = "#4A4D54"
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

// cap draws a small key with a text.
func (d *drawer) cap(v view.Item) drawing {
	idle, _ := d.r.Layout.Colors.Tone("idle")
	bg, ink := idle.BG, idle.Label
	w, h := float64(v.W), float64(v.H)
	size := math.Round(min(h, w*1.5) * capText) // the same for all letters on narrow keys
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
	return svg(v.W, v.H, body)
}

// button draws a button of a gamepad, in the shape of a hard key. lit is for the one that is down.
func (d *drawer) button(v view.Item, lit bool) drawing {
	idle, _ := d.r.Layout.Colors.Tone("idle")
	bg, ink := idle.BG, v.Color
	if lit {
		bg, ink = v.Color, theme.Ground
	}
	w, h := float64(v.H), float64(v.W)
	size := math.Round(min(w, h) * buttonText)
	return svg(v.H, v.W, rect(capGap, capGap, w-2*capGap, h-2*capGap, capRadius, fill(bg))+d.centred(v.Cap, w/2, h/2+size*0.35, size, 700, ink))
}

// turned turns a drawing for a person who holds the player with its top to
// the left.
func turned(d drawing) drawing {
	i, j := strings.Index(d.svg, ">")+1, strings.LastIndex(d.svg, "</svg>")
	return svg(d.h, d.w, `<g transform="matrix(0 1 -1 0 `+n(float64(d.h))+` 0)">`+d.svg[i:j]+`</g>`)
}

func circle(x, y, r float64, color string) string {
	return rect(x-r, y-r, 2*r, 2*r, r, fill(color))
}

// knob draws what moves on the pad of a stick.
func (d *drawer) knob(size int) drawing {
	idle, _ := d.r.Layout.Colors.Tone("idle")
	r := float64(size) / 2
	return svg(size, size, circle(r, r, r-1, idle.BG)+circle(r, r, r*0.72, knobColor))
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

// pad draws a square pad with a grid of points.
func pad(x, y, size int) string {
	const step = 24
	s, px, py := float64(size), float64(x), float64(y)
	body := rect(px+inset, py+inset, s-2*inset, s-2*inset, padRadius, fill(padColor))
	first := math.Mod(s/2, step)
	if first < step/2 {
		first += step
	}
	for y := first; y <= s-step/2; y += step {
		for x := first; x <= s-step/2; x += step {
			body += rect(px+x-1, py+y-1, 2, 2, 1, fill(dotColor))
		}
	}
	return body
}

// bar draws a strip that something moves along, with a mark in its middle.
func bar(x, y, w, h int) string {
	px, py, pw, ph := float64(x), float64(y), float64(w), float64(h)
	return rect(px+1, py+1, pw-2, ph-2, (min(pw, ph)-2)/2, fill(padColor)) + circle(px+pw/2, py+ph/2, 1.5, dotColor)
}

// dotted draws a circle of points.
func dotted(x, y, r float64) string {
	const points = 48
	body := ""
	for i := range points {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / points)
		body += circle(math.Round((x+r*cos)*8)/8, math.Round((y+r*sin)*8)/8, 1.25, knobColor)
	}
	return body
}

// The strips that scroll are at the right and at the bottom of a trackpad.
// They take a finger a little before their picture begins.
const padStrip, padEdge = 24, 32

func trackpad() drawing {
	const size = padSize - padStrip - 4
	mark := func(points string) string {
		return `<path d="` + points + `" stroke="` + knobColor + `" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" fill="none"/>`
	}
	const at, far = padSize - padStrip, size - 16
	c := n(float64(at) + padStrip/2)
	e := n(float64(far))
	return svg(padSize, padSize, pad(0, 0, size)+bar(at, 0, padStrip, size)+bar(0, at, size, padStrip)+
		mark("M"+n(float64(at)+7)+" 21L"+c+" 16L"+n(float64(at)+17)+" 21")+mark("M"+n(float64(at)+7)+" "+n(far-5)+"L"+c+" "+e+"L"+n(float64(at)+17)+" "+n(far-5))+
		mark("M21 "+n(float64(at)+7)+"L16 "+c+"L21 "+n(float64(at)+17))+mark("M"+n(far-5)+" "+n(float64(at)+7)+"L"+e+" "+c+"L"+n(far-5)+" "+n(float64(at)+17)))
}

// PadSVG gives the picture of a trackpad.
func PadSVG() string { return trackpad().svg }

var padHints = []view.Hint{{Key: "Tap", Does: "left"}, {Key: "Hold", Does: "right"}, {Key: "Edges", Does: "scroll"}}

// hints draws a short help in columns.
func (d *drawer) hints(all []view.Hint, w, h int) drawing {
	idle, _ := d.r.Layout.Colors.Tone("idle")
	body, y := "", float64(h)/2
	for i, hint := range all {
		x := float64(w) * (float64(i) + 0.5) / float64(len(all))
		body += d.centred(hint.Key, x, y-4, 17, 600, idle.Label) + d.centred(hint.Does, x, y+14, 15, 500, d.quiet())
	}
	return svg(w, h, body)
}
