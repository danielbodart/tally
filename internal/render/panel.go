package render

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// BalanceLevels is the level of each side, in percent, and the marker, as
// a fraction of the track from the left.
type BalanceLevels struct {
	Left, Right, Marker float64
}

// Balance gives the levels of a balance position. The marker sits toward
// the side that is louder: a position of -30 lowers the left side to 70 %
// and puts the marker at 65 %, toward the right.
func Balance(position float64) BalanceLevels {
	p := math.Max(-100, math.Min(100, position))
	b := BalanceLevels{Left: 100, Right: 100, Marker: 0.5 - p/200}
	if p < 0 {
		b.Left = 100 + p
	}
	if p > 0 {
		b.Right = 100 - p
	}
	return b
}

// The panel layout, as panel.ts computes it.
var (
	panelW  = float64(theme.LCD.Segment)
	panelH  = float64(theme.LCD.Height)
	content = panelW - 2*theme.LCD.PadX
	barY    = panelH - theme.LCD.PadY - theme.LCD.Bar
)

func (r Renderer) caption(label string, x, baseline float64, fill string, right bool) string {
	t := jsfmt.Upper(label)
	c := theme.LCD.Caption
	if right {
		x -= r.M.Width(t, c.Size, c.Weight, c.LetterSpacing)
	}
	return textSVG(textRun{text: t, x: x, baseline: baseline, size: c.Size, weight: c.Weight, fill: fill, letterSpacing: c.LetterSpacing})
}

func (r Renderer) figure(value string, right, baseline, size float64, fill string) string {
	w := r.M.Width(value, size, 700, 0)
	return textSVG(textRun{text: value, x: right - w, baseline: baseline, size: size, weight: 700, fill: fill})
}

func barRect(x, width float64, color string) string {
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.String(barY) + `" width="` + jsfmt.N(width) + `" height="` +
		jsfmt.String(theme.LCD.Bar) + `" rx="` + jsfmt.String(theme.LCD.Bar/2) + `" fill="` + color + `"/>`
}

func percent(v float64, known bool) string {
	if !known {
		return "–"
	}
	return jsfmt.String(jsfmt.Round(v)) + "%"
}

func (r Renderer) level(p view.Level) string {
	lcd := theme.LCD
	bigBase := lcd.PadY + 4 + capHeight(lcd.Big.Size)
	var b strings.Builder
	b.WriteString(r.caption(p.Label, lcd.PadX, bigBase, lcd.Muted, false))
	fig := lcd.Text
	if p.Muted {
		fig = lcd.Muted
	}
	b.WriteString(r.figure(percent(p.Value, p.HasValue), panelW-lcd.PadX, bigBase, lcd.Big.Size, fig))
	badge := ""
	switch {
	case p.Muted:
		badge = "MUTED"
	case p.Badge:
		badge = "LIVE"
	}
	color := lcd.Level
	switch {
	case p.Muted:
		color = lcd.Alert
	case p.Color != "":
		color = p.Color
	}
	width := content
	if badge != "" {
		c := lcd.Caption
		bw := r.M.Width(badge, c.Size, c.Weight, c.LetterSpacing)
		width = content - bw - 10
		base := barY + lcd.Bar/2 + capHeight(c.Size)/2
		b.WriteString(textSVG(textRun{text: badge, x: panelW - lcd.PadX - bw, baseline: base, size: c.Size, weight: c.Weight, fill: color, letterSpacing: c.LetterSpacing}))
	}
	b.WriteString(barRect(lcd.PadX, width, lcd.Track))
	if p.HasValue {
		if w := width * math.Max(0, math.Min(100, p.Value)) / 100; w > 0 {
			b.WriteString(barRect(lcd.PadX, w, color))
		}
	}
	return b.String()
}

func (r Renderer) balance(p view.Balance) string {
	lcd := theme.LCD
	leftColor, rightColor := lcd.Left, lcd.Right
	if p.LeftColor != "" {
		leftColor = p.LeftColor
	}
	if p.RightColor != "" {
		rightColor = p.RightColor
	}
	var bl BalanceLevels
	if p.HasPosition {
		bl = Balance(p.Position)
	}
	capBase := lcd.PadY + 4 + capHeight(lcd.Caption.Size)
	valueBase := capBase + 6 + capHeight(lcd.Value.Size)
	var b strings.Builder
	b.WriteString(r.caption(p.Left, lcd.PadX, capBase, leftColor, false))
	b.WriteString(r.caption(p.Right, panelW-lcd.PadX, capBase, rightColor, true))
	b.WriteString(textSVG(textRun{text: percent(bl.Left, p.HasPosition), x: lcd.PadX, baseline: valueBase, size: lcd.Value.Size, weight: 700, fill: lcd.Text}))
	b.WriteString(r.figure(percent(bl.Right, p.HasPosition), panelW-lcd.PadX, valueBase, lcd.Value.Size, lcd.Text))
	b.WriteString(barRect(lcd.PadX, content, lcd.Track))
	centre := lcd.PadX + content/2
	plain := func(x, w float64, color string) string {
		return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.String(barY) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.String(lcd.Bar) + `" fill="` + color + `"/>`
	}
	x := lcd.PadX + content*bl.Marker
	if p.HasPosition {
		// From the centre to the marker, in the colour of the louder side.
		if x > centre {
			b.WriteString(plain(centre, x-centre, rightColor))
		}
		if x < centre {
			b.WriteString(plain(x, centre-x, leftColor))
		}
	}
	b.WriteString(`<rect x="` + jsfmt.N(centre-1) + `" y="` + jsfmt.String(barY-4) + `" width="2" height="` + jsfmt.String(lcd.Bar+8) + `" fill="` + lcd.Muted + `"/>`)
	if p.HasPosition {
		b.WriteString(`<circle cx="` + jsfmt.N(x) + `" cy="` + jsfmt.String(barY+lcd.Bar/2) + `" r="` + jsfmt.String(lcd.Marker/2) + `" fill="` + lcd.Text + `"/>`)
	}
	return b.String()
}

// Ellipsize cuts text to fit maxWidth, with "…" if cut. It finds the
// longest start, in code points, that fits with the "…", by a binary
// search. White space before the "…" goes.
func Ellipsize(m Measurer, text string, size float64, weight int, maxWidth, letterSpacing float64) string {
	if m.Width(text, size, weight, letterSpacing) <= maxWidth {
		return text
	}
	chars := []rune(text)
	lo, hi := 0, len(chars)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		s := jsfmt.TrimEnd(string(chars[:mid])) + "…"
		if m.Width(s, size, weight, letterSpacing) <= maxWidth {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return jsfmt.TrimEnd(string(chars[:lo])) + "…"
}

func (r Renderer) nowPlaying(p view.NowPlaying) string {
	lcd, now := theme.LCD, theme.Now
	width := panelW - 2*now.PadX
	c := lcd.Caption
	capBase := lcd.PadY + 2 + capHeight(c.Size)
	barTop := panelH - lcd.PadY - now.Bar
	var b strings.Builder
	bar := func(fraction float64, known bool, color string) {
		b.WriteString(`<rect x="` + jsfmt.String(now.PadX) + `" y="` + jsfmt.String(barTop) + `" width="` + jsfmt.String(width) +
			`" height="` + jsfmt.String(now.Bar) + `" rx="` + jsfmt.String(now.Bar/2) + `" fill="` + lcd.Track + `"/>`)
		if known && fraction > 0 {
			w := math.Max(now.Bar, width*math.Min(1, fraction))
			b.WriteString(`<rect x="` + jsfmt.String(now.PadX) + `" y="` + jsfmt.String(barTop) + `" width="` + jsfmt.N(w) +
				`" height="` + jsfmt.String(now.Bar) + `" rx="` + jsfmt.String(now.Bar/2) + `" fill="` + color + `"/>`)
		}
	}
	if !p.HasTrack {
		b.WriteString(textSVG(textRun{text: "NO PLAYER", x: now.PadX, baseline: capBase, size: c.Size, weight: c.Weight, fill: now.Dim, letterSpacing: c.LetterSpacing}))
		bar(0, false, now.Fill)
		return b.String()
	}
	t := p.Track
	playing := t.Status == "playing"
	// The tag first, so the source gives way to it.
	sourceWidth := width
	if !playing {
		word := "STOPPED"
		if t.Status == "paused" {
			word = "PAUSED"
		}
		tw := r.M.Width(word, now.Tag, 700, 0.08)
		const padX = 5.0
		h := capHeight(now.Tag) + 8
		x := panelW - now.PadX - tw - 2*padX
		y := capBase - capHeight(c.Size)/2 - h/2
		b.WriteString(`<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(tw+2*padX) + `" height="` + jsfmt.N(h) +
			`" rx="3" fill="` + lcd.Muted + `"/>`)
		b.WriteString(textSVG(textRun{text: word, x: x + padX, baseline: y + 4 + capHeight(now.Tag), size: now.Tag, weight: 700, fill: lcd.BG, letterSpacing: 0.08}))
		sourceWidth = x - now.PadX - 8
	}
	source := Ellipsize(r.M, jsfmt.Upper(t.Source), c.Size, c.Weight, sourceWidth, c.LetterSpacing)
	b.WriteString(textSVG(textRun{text: source, x: now.PadX, baseline: capBase, size: c.Size, weight: c.Weight, fill: lcd.Muted, letterSpacing: c.LetterSpacing}))
	titleBase := capBase + 9 + capHeight(now.Title) + 1
	title := t.Title
	if title == "" {
		title = "Unknown"
	}
	titleFill := lcd.Muted
	if playing {
		titleFill = lcd.Text
	}
	b.WriteString(textSVG(textRun{text: Ellipsize(r.M, title, now.Title, 700, width, 0), x: now.PadX, baseline: titleBase, size: now.Title, weight: 700, fill: titleFill}))
	if t.Artist != "" {
		artistBase := titleBase + 6 + capHeight(now.Artist) + 1
		b.WriteString(textSVG(textRun{text: Ellipsize(r.M, t.Artist, now.Artist, 500, width, 0), x: now.PadX, baseline: artistBase, size: now.Artist, weight: 500, fill: lcd.Muted}))
	}
	barColor := lcd.Muted
	if playing {
		barColor = now.Fill
	}
	bar(t.Progress, t.HasProgress, barColor)
	return b.String()
}

func (r Renderer) panel(p view.Panel) string {
	lcd := theme.LCD
	var b strings.Builder
	b.WriteString(`<rect width="` + jsfmt.String(panelW) + `" height="` + jsfmt.String(panelH) + `" fill="` + lcd.BG + `"/>`)
	switch p.Kind {
	case view.PanelLevel:
		b.WriteString(r.level(p.Level))
	case view.PanelBalance:
		b.WriteString(r.balance(p.Balance))
	case view.PanelNowPlaying:
		b.WriteString(r.nowPlaying(p.NowPlaying))
	}
	if !p.Last {
		b.WriteString(separator())
	}
	return svg(jsfmt.String(panelW), jsfmt.String(panelH), b.String())
}

func separator() string {
	return `<rect x="` + jsfmt.String(panelW-1) + `" y="0" width="1" height="` + jsfmt.String(panelH) + `" fill="` + theme.LCD.Separator + `"/>`
}

// calibrationDials are the captions of the first three panels of
// `tally calibrate`, and the value each shows.
var calibrationDials = [...]struct {
	label string
	value func(view.KeyArea) int
}{
	{"Offset x", func(a view.KeyArea) int { return a.X }},
	{"Offset y", func(a view.KeyArea) int { return a.Y }},
	{"Inset", func(a view.KeyArea) int { return a.Inset }},
}

// calibrationPanel is panel index of `tally calibrate`: a dial's caption
// and value, or how to end on the last panel.
func (r Renderer) calibrationPanel(index int, a view.KeyArea) string {
	lcd := theme.LCD
	c := lcd.Caption
	var b strings.Builder
	b.WriteString(`<rect width="` + jsfmt.String(panelW) + `" height="` + jsfmt.String(panelH) + `" fill="` + lcd.BG + `"/>`)
	if index >= 0 && index < len(calibrationDials) {
		d := calibrationDials[index]
		base := lcd.PadY + 4 + capHeight(lcd.Big.Size)
		b.WriteString(textSVG(textRun{text: jsfmt.Upper(d.label), x: lcd.PadX, baseline: base, size: c.Size, weight: c.Weight, fill: lcd.Muted, letterSpacing: c.LetterSpacing}))
		v := num(d.value(a))
		w := r.M.Width(v, lcd.Big.Size, 700, 0)
		b.WriteString(textSVG(textRun{text: v, x: panelW - lcd.PadX - w, baseline: base, size: lcd.Big.Size, weight: 700, fill: lcd.Text}))
		b.WriteString(textSVG(textRun{text: "TURN TO CHANGE", x: lcd.PadX, baseline: panelH - lcd.PadY, size: c.Size, weight: c.Weight, fill: lcd.Muted, letterSpacing: c.LetterSpacing}))
	} else {
		b.WriteString(textSVG(textRun{text: "CTRL-C TO END", x: lcd.PadX, baseline: panelH - lcd.PadY, size: c.Size, weight: c.Weight, fill: lcd.Muted, letterSpacing: c.LetterSpacing}))
	}
	if index != 3 {
		b.WriteString(separator())
	}
	return svg(jsfmt.String(panelW), jsfmt.String(panelH), b.String())
}
