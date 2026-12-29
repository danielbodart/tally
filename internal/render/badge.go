package render

import (
	"math"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The badges of the headset faces: a small mark in the top-right corner
// of the 120 px face, and the battery percent after the state word.

// BadgeIconCut is how much smaller the icon is on a face with a badge,
// so that the two do not touch: 54 px becomes 48 px.
const BadgeIconCut = 6

// The places of the badges in the 120 px face.
const (
	// The battery: its body, without the nub on the right.
	batteryX, batteryY, batteryW, batteryH = 88.0, 9.0, 21.0, 11.0
	// The pips in the body.
	batteryPips = 4
	// A mark (the Bluetooth rune or the headset): its 24-unit grid at
	// this place and size.
	markX, markY, markSize, markStroke = 92.0, 7.0, 20.0, 2.4
)

// fitLines gives the two lines of a forced label (upper case; an empty
// second line is left out) at the largest size from k.Label down to
// k.MinLabel, in steps of 0.5, at which both fit. If none fits, the size
// makes the widest line fit, as FitLabelIn does.
func (r Renderer) fitLines(k theme.KeyLayout, given [2]string, maxWidth float64) ([]string, float64) {
	var lines []string
	for _, l := range given {
		if l = jsfmt.Upper(l); l != "" {
			lines = append(lines, l)
		}
	}
	widest := func(size float64) float64 {
		w := 0.0
		for _, l := range lines {
			w = math.Max(w, r.M.Width(l, size, k.LabelWeight, k.LetterSpacing))
		}
		return w
	}
	for i := 0; k.Label-float64(i)*0.5 >= k.MinLabel; i++ {
		size := k.Label - float64(i)*0.5
		if widest(size) <= maxWidth {
			return lines, size
		}
	}
	return lines, k.MinLabel * maxWidth / widest(k.MinLabel)
}

// stateLine is the state word with the battery after it.
type stateLine struct {
	// word is the state word and its separator, as "ACTIVE · ", or "".
	word    string
	battery view.Battery
}

func (l stateLine) percent() string { return strconv.Itoa(l.battery.Percent) + "%" }

// The bolt before the percent is this wide, in em. A low percent sits in
// a plate that is pillPad em wider on each side.
const boltEm, pillPad = 0.75, 0.25

func (r Renderer) stateWidth(k theme.KeyLayout, l stateLine, size float64, weight int) float64 {
	w := r.M.Width(l.word, size, weight, k.LetterSpacing) + r.M.Width(l.percent(), size, weight, k.LetterSpacing)
	if l.battery.Charging {
		w += boltEm * size
	}
	if l.battery.Level != view.BatteryOK {
		w += 2 * pillPad * size
	}
	return w
}

// fitState gives the largest size, from size down in steps of 0.5, at
// which the state line fits.
func (r Renderer) fitState(k theme.KeyLayout, l stateLine, size float64, weight int, maxWidth float64) float64 {
	for size > 1 && r.stateWidth(k, l, size, weight) > maxWidth {
		size -= 0.5
	}
	return size
}

// stateSVG draws the state line from x, on the baseline given.
func (r Renderer) stateSVG(k theme.KeyLayout, c theme.Colors, l stateLine, x, baseline, size float64, weight int, color string) string {
	var b strings.Builder
	run := func(text, fill string) {
		b.WriteString(textSVG(textRun{text: text, x: x, baseline: baseline, size: size, weight: weight, fill: fill, letterSpacing: k.LetterSpacing}))
		x += r.M.Width(text, size, weight, k.LetterSpacing)
	}
	if l.word != "" {
		run(l.word, color)
	}
	ink := batteryInk(l.battery, color, c)
	capH := capHeight(size)
	if l.battery.Level != view.BatteryOK {
		w := r.stateWidth(k, stateLine{battery: l.battery}, size, weight)
		b.WriteString(rectSVG(x, baseline-capH-0.28*size, w, capH+0.56*size, 3, c.Base().Battery.Plate, ""))
		x += pillPad * size
	}
	if l.battery.Charging {
		b.WriteString(pathSVG(theme.Bolt, x-0.1*size, baseline-capH-0.12*size, 0.95*size, ink, true, 0.5))
		x += boltEm * size
	}
	run(l.percent(), ink)
	return b.String()
}

// batteryInk gives the colour of the battery: the low colours, or the
// colour given.
func batteryInk(bt view.Battery, color string, c theme.Colors) string {
	switch bt.Level {
	case view.BatteryLow:
		return c.BatteryLowColor()
	case view.BatteryCritical:
		return c.BatteryCriticalColor()
	}
	return color
}

// badgeSVG draws the badge of a face in its top-right corner.
func badgeSVG(f view.Face, tone theme.Tone, c theme.Colors) string {
	switch f.Badge {
	case view.BadgeBattery:
		return batteryBadgeSVG(f.Battery, tone.Icon, c)
	case view.BadgeBluetooth:
		return pathSVG(theme.BluetoothRune, markX, markY, markSize, tone.Icon, false, markStroke)
	case view.BadgeHeadset:
		return pathSVG(theme.HeadsetMark, markX, markY, markSize, tone.Icon, false, markStroke)
	case view.BadgePower:
		return pathSVG(theme.PowerMark, markX, markY, markSize, tone.Icon, false, markStroke)
	}
	return ""
}

// batteryBadgeSVG draws a battery with four pips. Each pip is a quarter
// of the charge: 66% fills three. A charge above 0 fills one pip at
// least. Empty pips are faint. While it charges, the pips are faint too
// and a bolt is on top. A low battery is amber or red, on a dark plate.
func batteryBadgeSVG(bt view.Battery, color string, c theme.Colors) string {
	var b strings.Builder
	x, y, w, h := batteryX, batteryY, batteryW, batteryH
	ink := batteryInk(bt, color, c)
	if bt.Level != view.BatteryOK {
		b.WriteString(rectSVG(x-3, y-3, w+8, h+6, 4, c.Base().Battery.Plate, ""))
	}
	b.WriteString(`<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.N(h) +
		`" rx="2" fill="none" stroke="` + ink + `" stroke-width="1.6"/>`)
	b.WriteString(rectSVG(x+w+0.8, y+3.5, 1.8, 4, 0.8, ink, ""))
	full := Pips(bt.Percent)
	const gap = 1.0
	pw := (w - 4 - gap*(batteryPips-1)) / batteryPips
	for i := 0; i < batteryPips; i++ {
		opacity := ""
		switch {
		case i >= full:
			opacity = ` fill-opacity="0.25"`
		case bt.Charging:
			opacity = ` fill-opacity="0.45"`
		}
		b.WriteString(rectSVG(x+2+float64(i)*(pw+gap), y+2, pw, h-4, 0.6, ink, opacity))
	}
	if bt.Charging {
		b.WriteString(pathSVG(theme.Bolt, x+w/2-6.5, y-1, 13, ink, true, 0.8))
	}
	return b.String()
}

// Pips gives how many of the four pips a charge fills: one for each
// quarter, rounded up, so any charge above 0 shows.
func Pips(percent int) int {
	return max(0, min(batteryPips, (percent+24)/25))
}

func rectSVG(x, y, w, h, rx float64, fill, extra string) string {
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.N(h) +
		`" rx="` + jsfmt.N(rx) + `" fill="` + fill + `"` + extra + `/>`
}

// pathSVG draws a path of the 24-unit grid at x, y and size, as a stroke
// or filled and stroked.
func pathSVG(d string, x, y, size float64, color string, filled bool, strokeWidth float64) string {
	fill := "none"
	if filled {
		fill = color
	}
	return `<g transform="translate(` + jsfmt.N(x) + ` ` + jsfmt.N(y) + `) scale(` + jsfmt.String(jsfmt.RoundTo(size/24, 10000)) + `)">` +
		`<path d="` + d + `" fill="` + fill + `" stroke="` + color + `" stroke-width="` + jsfmt.String(strokeWidth) +
		`" stroke-linecap="round" stroke-linejoin="round"/></g>`
}
