package render

import (
	"math"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The tune panel of the configuration mode: a band with a sample of the
// colour at the top, then a bar for each of H, S and L. As the other
// panels of the mode, its sizes are fixed.

// tuneBand is the middle of the sample band; tuneRows the top of the
// first bar, and tuneRowGap the space from one bar to the next.
const (
	tuneBand   = 16.0
	tuneRows   = 40.0
	tuneRowGap = 20.0
	tuneBarX   = 32.0
	tuneBarW   = 112.0
)

func (r Renderer) tune(t view.Tune) string {
	lcd := theme.LCD
	colors := r.layout().Colors
	f, _ := theme.ColorFieldOf(t.Color)
	c := f.Of(colors)
	right := panelW - editor.padX
	var b strings.Builder

	// The defs of the bars.
	stops := func(id string, cs ...string) {
		b.WriteString(`<linearGradient id="` + id + `" x1="0" y1="0" x2="1" y2="0">`)
		for i, s := range cs {
			b.WriteString(`<stop offset="` + jsfmt.N(float64(i)/float64(len(cs)-1)) + `" stop-color="` + s + `"/>`)
		}
		b.WriteString(`</linearGradient>`)
	}
	b.WriteString("<defs>")
	var hues []string
	for i := 0; i <= 12; i++ {
		hues = append(hues, theme.HexOfHSL(float64(i*30), 85, 55))
	}
	stops("tune-h", hues...)
	stops("tune-s", theme.HexOfHSL(t.H, 0, t.L), theme.HexOfHSL(t.H, 100, t.L))
	stops("tune-l", "#000000", theme.HexOfHSL(t.H, t.S, 50), "#FFFFFF")
	b.WriteString("</defs>")

	// The band: a sample, its contrast and a tag.
	sample, ratio, tag := r.tuneSample(f, colors)
	b.WriteString(sample.svg)
	b.WriteString(r.plainText(strconv.FormatFloat(math.Floor(ratio*10)/10, 'f', 1, 64)+":1", editor.padX+sample.width+8, tuneBand+capHeight(15)/2, 15, 700, lcd.Text, false))
	if t.Nix {
		s, _ := r.nixTag(right)
		b.WriteString(s)
	} else {
		if tag == "" {
			tag = c
		}
		b.WriteString(r.editorCaption(tag, right, tuneBand+capHeight(editor.captionSize)/2, lcd.Muted, true))
	}

	// The bars.
	rows := []struct {
		name, value, fill string
		f                 float64
	}{
		{"H", jsfmt.String(math.Round(t.H)) + "°", "url(#tune-h)", t.H / 360},
		{"S", jsfmt.String(math.Round(t.S)) + "%", "url(#tune-s)", t.S / 100},
		{"L", jsfmt.String(math.Round(t.L)) + "%", "url(#tune-l)", t.L / 100},
	}
	for i, row := range rows {
		y := tuneRows + float64(i)*tuneRowGap
		on := i == t.Channel
		labelFill, valueFill, weight, h := lcd.Muted, lcd.Muted, 500, 5.0
		if on {
			labelFill, valueFill, weight, h = lcd.Right, lcd.Text, 700, 7
		}
		base := y + 3.5 + capHeight(15)/2
		b.WriteString(r.plainText(row.name, editor.padX, base, 15, 700, labelFill, false))
		top := y + (7-h)/2
		b.WriteString(rectSVG(tuneBarX, top, tuneBarW, h, h/2, row.fill, ""))
		x := tuneBarX + tuneBarW*math.Max(0, math.Min(1, row.f))
		if on {
			b.WriteString(rectSVG(x-1.5, top-4, 3, h+8, 1.5, lcd.Text, ""))
		} else {
			b.WriteString(rectSVG(x-1, top-2, 2, h+4, 0, lcd.Text, ""))
		}
		b.WriteString(r.plainText(row.value, right, base, 15, weight, valueFill, true))
	}
	return b.String()
}

type tuneSampleSVG struct {
	svg   string
	width float64
}

// tuneSample draws a small live copy of what uses the colour: a key in
// the tone, or the part of the strip. It gives the contrast of the
// colour with what it is on, and the INK tag of a key tone.
func (r Renderer) tuneSample(f theme.ColorField, colors theme.Colors) (tuneSampleSVG, float64, string) {
	const keyW, keyH, barW, barH = 32.0, 20.0, 48.0, 6.0
	x, keyY, barY := editor.padX, tuneBand-keyH/2, tuneBand-barH/2
	lcd := colors.LCD()
	c := f.Of(colors)
	key := func(tone theme.Tone, text, fill string) string {
		return chipKey(x, keyY, keyW, keyH, tone.BG) + r.centred(text, x+keyW/2, tuneBand+capHeight(13)/2, 13, 700, fill)
	}
	bar := func(parts ...string) string {
		var b strings.Builder
		b.WriteString(rectSVG(x, barY, barW, barH, barH/2, lcd.Track, ""))
		b.WriteString(strings.Join(parts, ""))
		return b.String()
	}
	fill := func(fraction float64, color string) string {
		return rectSVG(x, barY, barW*fraction, barH, barH/2, color, "")
	}
	idle, _ := colors.Tone("idle")
	switch f.Role {
	case theme.RoleBackground:
		tone, _ := colors.Tone(f.Tone)
		word := "INK LIGHT"
		if theme.Luminance(tone.Label) < theme.Luminance(tone.BG) {
			word = "INK DARK"
		}
		return tuneSampleSVG{key(tone, "Aa", tone.Label), keyW}, theme.Contrast(tone.BG, tone.Label), word
	case theme.RoleAccent:
		return tuneSampleSVG{key(idle, "Aa", c), keyW}, theme.Contrast(idle.BG, c), ""
	}
	switch f.Name {
	case "warn":
		return tuneSampleSVG{chipKey(x, keyY, keyW, keyH, idle.BG) +
			`<rect x="` + jsfmt.N(x+1) + `" y="` + jsfmt.N(keyY+1) + `" width="` + jsfmt.N(keyW-2) + `" height="` + jsfmt.N(keyH-2) +
			`" rx="3" fill="none" stroke="` + c + `" stroke-width="2"/>`, keyW}, theme.Contrast(idle.BG, c), ""
	case "batteryLow", "batteryCritical":
		plate := theme.Tone{BG: theme.Battery.Plate}
		return tuneSampleSVG{key(plate, "15%", c), keyW}, theme.Contrast(theme.Battery.Plate, c), ""
	case "left", "right":
		mid := x + barW/2
		return tuneSampleSVG{bar(
			rectSVG(mid-barW/4, barY, barW/4, barH, 0, lcd.Left, ""),
			rectSVG(mid, barY, barW/4, barH, 0, lcd.Right, ""),
			rectSVG(mid-1, barY-3, 2, barH+6, 0, lcd.Muted, ""),
		), barW}, theme.Contrast(lcd.BG, c), ""
	case "track":
		return tuneSampleSVG{bar(fill(0.6, lcd.Level)), barW}, theme.Contrast(lcd.BG, c), ""
	case "progress":
		return tuneSampleSVG{bar(fill(0.4, c)), barW}, theme.Contrast(lcd.BG, c), ""
	}
	// level, muted
	return tuneSampleSVG{bar(fill(0.6, c)), barW}, theme.Contrast(lcd.BG, c), ""
}

// chipKey is a small key face of a colour, with a faint ring when the
// colour is close to the strip's black.
func chipKey(x, y, w, h float64, color string) string {
	ring := ""
	if theme.Contrast(color, theme.LCD.BG) < 1.6 {
		ring = ` stroke="` + theme.Now.Dim + `" stroke-width="1"`
	}
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.N(h) +
		`" rx="4" fill="` + color + `"` + ring + `/>`
}

// centred draws text with its middle at x.
func (r Renderer) centred(text string, x, baseline, size float64, weight int, fill string) string {
	return textSVG(textRun{text: text, x: x - r.M.Width(text, size, weight, 0)/2, baseline: baseline, size: size, weight: weight, fill: fill})
}
