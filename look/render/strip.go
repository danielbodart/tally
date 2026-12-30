package render

import (
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The strip view: one picture over the four panels, as one 800 x 100
// image. Each panel draws its part of it, so the deck needs no other
// path for it. The sizes are fixed, as the configuration mode's are: the
// text must stay easy to read.
//
// Three lines: the caption (the title, and the place of the step or how
// to close), the steps in a row with a mark for each status, and the
// bottom line: the step that failed and why, or the step that runs.

var strip = struct {
	padX, captionBase       float64
	stepsBase, stepSize     float64
	focusBase, focusSize    float64
	reasonSize, markR, gapX float64
}{
	padX: 14, captionBase: 20,
	stepsBase: 50, stepSize: 16,
	focusBase: 86, focusSize: 24, reasonSize: 21,
	markR: 5, gapX: 22,
}

// stripPart is the panel Part of a strip view: the whole strip, moved
// left by the panels before it.
func (r Renderer) stripPart(s view.Strip) string {
	body := `<g transform="translate(` + jsfmt.String(-float64(s.Part)*panelW) + ` 0)">` + r.stripBody(s) + `</g>`
	return svg(jsfmt.String(panelW), jsfmt.String(panelH), body)
}

// Strip gives a strip view as one 800 x 100 image, for a review.
func (r Renderer) Strip(s view.Strip) string {
	w := float64(theme.LCD().Width)
	return svg(jsfmt.String(w), jsfmt.String(panelH), r.stripBody(s))
}

func (r Renderer) stripBody(s view.Strip) string {
	if s.Queue {
		return r.queueBody(s)
	}
	lcd := r.lcd()
	warn := r.layout().Colors.WarnColor()
	width := float64(theme.LCD().Width)
	right := width - strip.padX
	var b strings.Builder
	b.WriteString(`<rect width="` + jsfmt.String(width) + `" height="` + jsfmt.String(panelH) + `" fill="` + lcd.BG + `"/>`)

	// The caption.
	title := jsfmt.Upper(s.Title)
	x := strip.padX
	if title != "" {
		b.WriteString(r.editorCaption(title, x, strip.captionBase, lcd.Text, false))
		x += r.M.Width(title, editor.captionSize, 600, captionSpacing) + 10
	}
	hint := ""
	switch s.Kind {
	case view.StripError:
		b.WriteString(r.editorCaption("failed", x, strip.captionBase, warn, false))
		hint = "touch to close"
	case view.StripProgress:
		done := 0
		for _, st := range s.Steps[:s.Count] {
			if st.Status == view.StepDone {
				done++
			}
		}
		hint = jsfmt.String(float64(done)) + "/" + jsfmt.String(float64(s.Total)) + " done"
	}
	b.WriteString(r.editorCaption(hint, right, strip.captionBase, lcd.Muted, true))

	// The steps in a row.
	more := ""
	if s.Total > s.Count {
		more = "+" + jsfmt.String(float64(s.Total-s.Count))
	}
	room := right - strip.padX
	if more != "" {
		room -= r.M.Width(more, strip.stepSize, 600, 0) + strip.gapX
	}
	each := room
	if s.Count > 0 {
		each = (room-float64(s.Count-1)*strip.gapX)/float64(s.Count) - 2*strip.markR - 6
	}
	x = strip.padX
	for i, st := range s.Steps[:s.Count] {
		mark, fill := r.stepMark(st.Status, x+strip.markR, strip.stepsBase-capHeight(strip.stepSize)/2)
		b.WriteString(mark)
		tx := x + 2*strip.markR + 6
		name := ellipsize(r.M, st.Name, strip.stepSize, 600, each, 0)
		weight := 500
		if i == s.Focus {
			weight = 700
		}
		b.WriteString(r.plainText(name, tx, strip.stepsBase, strip.stepSize, weight, fill, false))
		x = tx + each + strip.gapX
	}
	if more != "" {
		b.WriteString(r.plainText(more, right, strip.stepsBase, strip.stepSize, 600, lcd.Muted, true))
	}

	// The bottom line.
	if s.Focus < 0 || s.Focus >= s.Count {
		return b.String()
	}
	name := s.Steps[s.Focus].Name
	switch s.Kind {
	case view.StripError:
		nameW := min(r.M.Width(name, strip.focusSize, 700, 0), (right-strip.padX)/2)
		b.WriteString(r.plainText(ellipsize(r.M, name, strip.focusSize, 700, nameW, 0), strip.padX, strip.focusBase, strip.focusSize, 700, lcd.Text, false))
		rx := strip.padX + nameW + 14
		b.WriteString(r.plainText(ellipsize(r.M, s.Reason, strip.reasonSize, 600, right-rx, 0), rx, strip.focusBase, strip.reasonSize, 600, warn, false))
	case view.StripProgress:
		b.WriteString(r.plainText(ellipsize(r.M, name, strip.focusSize, 700, right-strip.padX, 0), strip.padX, strip.focusBase, strip.focusSize, 700, lcd.Text, false))
	}
	return b.String()
}

// stepMark draws the mark of a step's status, centred at cx, cy, and
// gives the colour of the step's name.
func (r Renderer) stepMark(s view.StepStatus, cx, cy float64) (string, string) {
	lcd := r.lcd()
	dim := theme.Now().Dim
	circle := func(fill, stroke string) string {
		out := `<circle cx="` + jsfmt.N(cx) + `" cy="` + jsfmt.N(cy) + `" r="` + jsfmt.N(strip.markR) + `" fill="` + fill + `"`
		if stroke != "" {
			out += ` stroke="` + stroke + `" stroke-width="2"`
		}
		return out + `/>`
	}
	switch s {
	case view.StepDone:
		return circle(lcd.Level, ""), lcd.Text
	case view.StepFailed:
		return circle(r.layout().Colors.WarnColor(), ""), r.layout().Colors.WarnColor()
	case view.StepRunning:
		return circle(lcd.BG, lcd.Left) + `<circle cx="` + jsfmt.N(cx) + `" cy="` + jsfmt.N(cy) + `" r="2" fill="` + lcd.Left + `"/>`, lcd.Text
	case view.StepSkipped:
		return circle(lcd.BG, dim) + `<rect x="` + jsfmt.N(cx-3) + `" y="` + jsfmt.N(cy-1) + `" width="6" height="2" fill="` + dim + `"/>`, dim
	}
	return circle(lcd.BG, dim), lcd.Muted
}
