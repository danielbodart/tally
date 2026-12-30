package render

import (
	"math"
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// balanceLevels is the level of each side, in percent, and the marker, as
// a fraction of the track from the left.
type balanceLevels struct {
	Left, Right, Marker float64
}

// balanceOf gives the levels of a balance position. The marker sits toward
// the side that is louder: a position of -30 lowers the left side to 70 %
// and puts the marker at 65 %, toward the right.
func balanceOf(position float64) balanceLevels {
	p := math.Max(-100, math.Min(100, position))
	b := balanceLevels{Left: 100, Right: 100, Marker: 0.5 - p/200}
	if p < 0 {
		b.Left = 100 + p
	}
	if p > 0 {
		b.Right = 100 - p
	}
	return b
}

// The panel size, as panel.ts has it.
var (
	panelW = float64(theme.LCD().Segment)
	panelH = float64(theme.LCD().Height)
)

// panelBox is the layout of a level or balance panel.
type panelBox struct {
	theme.PanelLayout
	content, barY float64
}

func box(p theme.PanelLayout) panelBox {
	return panelBox{PanelLayout: p, content: panelW - p.PadLeft - p.PadRight, barY: panelH - p.PadBottom - p.Bar}
}

// captionRun is a caption in the layout's caption style.
func captionRun(p theme.PanelLayout, text string, x, baseline float64, fill string) textRun {
	return textRun{text: text, x: x, baseline: baseline, size: p.Caption, weight: p.CaptionWeight, fill: fill, letterSpacing: p.CaptionSpacing}
}

func (r Renderer) captionWidth(p theme.PanelLayout, text string) float64 {
	return r.M.Width(text, p.Caption, p.CaptionWeight, p.CaptionSpacing)
}

func (r Renderer) caption(p theme.PanelLayout, label string, x, baseline float64, fill string, right bool) string {
	t := jsfmt.Upper(label)
	if right {
		x -= r.captionWidth(p, t)
	}
	return textSVG(captionRun(p, t, x, baseline, fill))
}

func (r Renderer) figure(value string, right, baseline, size float64, weight int, fill string) string {
	w := r.M.Width(value, size, weight, 0)
	return textSVG(textRun{text: value, x: right - w, baseline: baseline, size: size, weight: weight, fill: fill})
}

func barRect(p panelBox, x, width float64, color string) string {
	return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.String(p.barY) + `" width="` + jsfmt.N(width) + `" height="` +
		jsfmt.String(p.Bar) + `" rx="` + jsfmt.String(p.Bar/2) + `" fill="` + color + `"/>`
}

func percent(v float64, known bool) string {
	if !known {
		return "–"
	}
	return jsfmt.String(jsfmt.Round(v)) + "%"
}

func (r Renderer) level(p view.Level) string {
	lcd, l := r.lcd(), box(r.layout().Panel)
	bigBase := l.PadTop + capHeight(l.Big)
	var b strings.Builder
	b.WriteString(r.caption(l.PanelLayout, p.Label, l.PadLeft, bigBase, lcd.Muted, false))
	fig := lcd.Text
	if p.Muted {
		fig = lcd.Muted
	}
	b.WriteString(r.figure(percent(p.Value, p.HasValue), panelW-l.PadRight, bigBase, l.Big, l.FigureWeight, fig))
	badge := ""
	switch {
	case p.Muted:
		badge = "MUTED"
	case p.Badge:
		badge = strings.ToUpper(view.LiveWord)
	}
	color := lcd.Level
	switch {
	case p.Muted:
		color = lcd.Alert
	case p.Color != "":
		color = p.Color
	}
	width := l.content
	if badge != "" {
		bw := r.captionWidth(l.PanelLayout, badge)
		width = l.content - bw - l.BadgeGap
		base := l.barY + l.Bar/2 + capHeight(l.Caption)/2
		b.WriteString(textSVG(captionRun(l.PanelLayout, badge, panelW-l.PadRight-bw, base, color)))
	}
	b.WriteString(barRect(l, l.PadLeft, width, lcd.Track))
	if p.HasValue {
		if w := width * math.Max(0, math.Min(100, p.Value)) / 100; w > 0 {
			b.WriteString(barRect(l, l.PadLeft, w, color))
		}
	}
	return b.String()
}

func (r Renderer) balance(p view.Balance) string {
	lcd, l := r.lcd(), box(r.layout().Panel)
	content, barY := l.content, l.barY
	leftColor, rightColor := lcd.Left, lcd.Right
	if p.LeftColor != "" {
		leftColor = p.LeftColor
	}
	if p.RightColor != "" {
		rightColor = p.RightColor
	}
	var bl balanceLevels
	if p.HasPosition {
		bl = balanceOf(p.Position)
	}
	capBase := l.PadTop + capHeight(l.Caption)
	valueBase := capBase + l.CaptionToValue + capHeight(l.Value)
	var b strings.Builder
	b.WriteString(r.caption(l.PanelLayout, p.Left, l.PadLeft, capBase, leftColor, false))
	b.WriteString(r.caption(l.PanelLayout, p.Right, panelW-l.PadRight, capBase, rightColor, true))
	b.WriteString(textSVG(textRun{text: percent(bl.Left, p.HasPosition), x: l.PadLeft, baseline: valueBase, size: l.Value, weight: l.FigureWeight, fill: lcd.Text}))
	b.WriteString(r.figure(percent(bl.Right, p.HasPosition), panelW-l.PadRight, valueBase, l.Value, l.FigureWeight, lcd.Text))
	b.WriteString(barRect(l, l.PadLeft, content, lcd.Track))
	centre := l.PadLeft + content/2
	plain := func(x, w float64, color string) string {
		return `<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.String(barY) + `" width="` + jsfmt.N(w) + `" height="` + jsfmt.String(l.Bar) + `" fill="` + color + `"/>`
	}
	x := l.PadLeft + content*bl.Marker
	if p.HasPosition {
		// From the centre to the marker, in the colour of the louder side.
		if x > centre {
			b.WriteString(plain(centre, x-centre, rightColor))
		}
		if x < centre {
			b.WriteString(plain(x, centre-x, leftColor))
		}
	}
	b.WriteString(`<rect x="` + jsfmt.N(centre-l.TickWidth/2) + `" y="` + jsfmt.String(barY-l.TickOverhang) + `" width="` + jsfmt.String(l.TickWidth) +
		`" height="` + jsfmt.String(l.Bar+2*l.TickOverhang) + `" fill="` + lcd.Muted + `"/>`)
	if p.HasPosition {
		b.WriteString(`<circle cx="` + jsfmt.N(x) + `" cy="` + jsfmt.String(barY+l.Bar/2) + `" r="` + jsfmt.String(l.Marker/2) + `" fill="` + lcd.Text + `"/>`)
	}
	return b.String()
}

// ellipsize cuts text to fit maxWidth, with "…" if cut. It finds the
// longest start, in code points, that fits with the "…", by a binary
// search. White space before the "…" goes.
func ellipsize(m Measurer, text string, size float64, weight int, maxWidth, letterSpacing float64) string {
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
	lcd, now := r.lcd(), r.layout().Colors.Base().Now
	pl := r.layout().Panel
	nl := pl.Now
	width := panelW - nl.PadLeft - nl.PadRight
	capBase := nl.PadTop + capHeight(pl.Caption)
	barTop := panelH - nl.PadBottom - nl.Bar
	var b strings.Builder
	bar := func(fraction float64, known bool, color string) {
		b.WriteString(`<rect x="` + jsfmt.String(nl.PadLeft) + `" y="` + jsfmt.String(barTop) + `" width="` + jsfmt.String(width) +
			`" height="` + jsfmt.String(nl.Bar) + `" rx="` + jsfmt.String(nl.Bar/2) + `" fill="` + lcd.Track + `"/>`)
		if known && fraction > 0 {
			w := math.Max(nl.Bar, width*math.Min(1, fraction))
			b.WriteString(`<rect x="` + jsfmt.String(nl.PadLeft) + `" y="` + jsfmt.String(barTop) + `" width="` + jsfmt.N(w) +
				`" height="` + jsfmt.String(nl.Bar) + `" rx="` + jsfmt.String(nl.Bar/2) + `" fill="` + color + `"/>`)
		}
	}
	if !p.HasTrack {
		b.WriteString(textSVG(captionRun(pl, "NO PLAYER", nl.PadLeft, capBase, now.Dim)))
		bar(0, false, r.layout().Colors.ProgressColor())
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
		tw := r.M.Width(word, nl.Tag, nl.TagWeight, pl.CaptionSpacing)
		h := capHeight(nl.Tag) + 2*nl.TagPadY
		x := panelW - nl.PadRight - tw - 2*nl.TagPadX
		y := capBase - capHeight(pl.Caption)/2 - h/2
		b.WriteString(`<rect x="` + jsfmt.N(x) + `" y="` + jsfmt.N(y) + `" width="` + jsfmt.N(tw+2*nl.TagPadX) + `" height="` + jsfmt.N(h) +
			`" rx="` + jsfmt.String(nl.TagRadius) + `" fill="` + lcd.Muted + `"/>`)
		b.WriteString(textSVG(textRun{text: word, x: x + nl.TagPadX, baseline: y + nl.TagPadY + capHeight(nl.Tag), size: nl.Tag, weight: nl.TagWeight, fill: lcd.BG, letterSpacing: pl.CaptionSpacing}))
		sourceWidth = x - nl.PadLeft - nl.TagGap
	}
	source := ellipsize(r.M, jsfmt.Upper(t.Source), pl.Caption, pl.CaptionWeight, sourceWidth, pl.CaptionSpacing)
	b.WriteString(textSVG(captionRun(pl, source, nl.PadLeft, capBase, lcd.Muted)))
	titleBase := capBase + nl.CaptionToTitle + capHeight(nl.Title)
	title := t.Title
	if title == "" {
		title = "Unknown"
	}
	titleFill := lcd.Muted
	if playing {
		titleFill = lcd.Text
	}
	b.WriteString(textSVG(textRun{text: ellipsize(r.M, title, nl.Title, nl.TitleWeight, width, 0), x: nl.PadLeft, baseline: titleBase, size: nl.Title, weight: nl.TitleWeight, fill: titleFill}))
	if t.Artist != "" {
		artistBase := titleBase + nl.TitleToArtist + capHeight(nl.Artist)
		b.WriteString(textSVG(textRun{text: ellipsize(r.M, t.Artist, nl.Artist, nl.ArtistWeight, width, 0), x: nl.PadLeft, baseline: artistBase, size: nl.Artist, weight: nl.ArtistWeight, fill: lcd.Muted}))
	}
	barColor := lcd.Muted
	if playing {
		barColor = r.layout().Colors.ProgressColor()
	}
	bar(t.Progress, t.HasProgress, barColor)
	return b.String()
}

func (r Renderer) panel(p view.Panel) string {
	lcd := r.lcd()
	var b strings.Builder
	b.WriteString(`<rect width="` + jsfmt.String(panelW) + `" height="` + jsfmt.String(panelH) + `" fill="` + lcd.BG + `"/>`)
	switch p.Kind {
	case view.PanelLevel:
		b.WriteString(r.level(p.Level))
	case view.PanelBalance:
		b.WriteString(r.balance(p.Balance))
	case view.PanelNowPlaying:
		b.WriteString(r.nowPlaying(p.NowPlaying))
	case view.PanelWheel:
		b.WriteString(r.wheel(p.Wheel))
	case view.PanelValue:
		b.WriteString(r.value(p.Value))
	case view.PanelTune:
		b.WriteString(r.tune(p.Tune))
	case view.PanelList:
		b.WriteString(r.list(p.List))
	case view.PanelText:
		b.WriteString(r.text(p.Text))
	}
	if !p.Last {
		b.WriteString(separator(r.lcd().Separator))
	}
	return svg(jsfmt.String(panelW), jsfmt.String(panelH), b.String())
}

func separator(color string) string {
	return `<rect x="` + jsfmt.String(panelW-1) + `" y="0" width="1" height="` + jsfmt.String(panelH) + `" fill="` + color + `"/>`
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
	lcd, l := r.lcd(), r.layout().Panel
	var b strings.Builder
	b.WriteString(`<rect width="` + jsfmt.String(panelW) + `" height="` + jsfmt.String(panelH) + `" fill="` + lcd.BG + `"/>`)
	if index >= 0 && index < len(calibrationDials) {
		d := calibrationDials[index]
		base := l.PadTop + capHeight(l.Big)
		b.WriteString(textSVG(captionRun(l, jsfmt.Upper(d.label), l.PadLeft, base, lcd.Muted)))
		b.WriteString(r.figure(num(d.value(a)), panelW-l.PadRight, base, l.Big, l.FigureWeight, lcd.Text))
		b.WriteString(textSVG(captionRun(l, "TURN TO CHANGE", l.PadLeft, panelH-l.PadBottom, lcd.Muted)))
	} else {
		b.WriteString(textSVG(captionRun(l, "CTRL-C TO END", l.PadLeft, panelH-l.PadBottom, lcd.Muted)))
	}
	if index != 3 {
		b.WriteString(separator(r.lcd().Separator))
	}
	return svg(jsfmt.String(panelW), jsfmt.String(panelH), b.String())
}
