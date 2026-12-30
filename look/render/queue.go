package render

import (
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The work queue: the steps of a press as chips in two rows of four,
// under a heading. Each chip shows the name of its step, a mark, and the
// state of its check: waiting, sent, checking (with what the check sees,
// such as "warming"), done, failed, or no check. A step is done only
// when its effect is confirmed.

var queue = struct {
	padX, headBase, top, rowH, gapX, gapY float64
	nameSize, wordSize, markR             float64
}{
	padX: 10, headBase: 19, top: 28, rowH: 32, gapX: 8, gapY: 4,
	nameSize: 15, wordSize: 11, markR: 6,
}

// queueCols is the number of chips in a row.
const queueCols = 4

func (r Renderer) queueBody(s view.Strip) string {
	lcd := r.lcd()
	warn := r.layout().Colors.WarnColor()
	width := float64(theme.LCD().Width)
	right := width - queue.padX - 4
	var b strings.Builder
	b.WriteString(r.background())

	// The heading: the title, and the count or the failure at the right.
	x := queue.padX + 4
	if s.Title != "" {
		b.WriteString(r.caps(s.Title, x, queue.headBase, 12, lcd.Text, false))
		x += r.M.Width(jsfmt.Upper(s.Title), 12, 600, captionSpacing) + 14
	}
	switch {
	case s.Kind == view.StripError:
		hint := "touch to close"
		hw := r.M.Width(jsfmt.Upper(hint), 12, 600, captionSpacing)
		b.WriteString(r.caps(hint, right, queue.headBase, 12, lcd.Muted, true))
		room := right - hw - 14 - x
		reason := "failed"
		if s.Reason != "" {
			reason = "failed: " + s.Reason
		}
		b.WriteString(r.plainText(ellipsize(r.M, reason, 14, 600, room, 0), x, queue.headBase, 14, 600, warn, false))
	case s.Done == s.Total && s.Total > 0:
		b.WriteString(r.caps("all done", right, queue.headBase, 12, lcd.Level, true))
	default:
		b.WriteString(r.caps(jsfmt.String(float64(s.Done))+"/"+jsfmt.String(float64(s.Total))+" done", right, queue.headBase, 12, lcd.Muted, true))
	}

	// The chips.
	w := (width - 2*queue.padX - (queueCols-1)*queue.gapX) / queueCols
	for i, st := range s.Steps[:s.Count] {
		cx := queue.padX + float64(i%queueCols)*(w+queue.gapX)
		cy := queue.top + float64(i/queueCols)*(queue.rowH+queue.gapY)
		b.WriteString(r.chip(st, cx, cy, w, queue.rowH))
	}
	return b.String()
}

// chip draws one step at x, y.
func (r Renderer) chip(st view.StripStep, x, y, w, h float64) string {
	lcd := r.lcd()
	warn := r.layout().Colors.WarnColor()
	var b strings.Builder
	fill, edge := blockFill, ""
	name, word, wordFill := lcd.Text, "", lcd.Muted
	switch st.Status {
	case view.StepPending:
		fill, name, word = tileFill, lcd.Muted, "waiting"
	case view.StepRunning:
		word = "sending"
	case view.StepSent:
		word, edge = "sent", lcd.Left
	case view.StepChecking:
		word, edge, wordFill = "checking", lcd.Left, lcd.Left
		if st.Detail != "" {
			word = st.Detail
		}
	case view.StepDone:
		fill, word, wordFill = tileFill, "done", lcd.Level
	case view.StepUnchecked:
		fill, word = tileFill, "no check"
	case view.StepFailed:
		edge, name, word, wordFill = warn, warn, "failed", warn
	case view.StepSkipped:
		fill, name, word = tileFill, stripGrey, "skipped"
	}
	b.WriteString(rect(x, y, w, h, 6, fill))
	if edge != "" {
		b.WriteString(outline(x+1, y+1, w-2, h-2, 5, 2, edge))
	}
	mx, my := x+12+queue.markR/2, y+h/2
	b.WriteString(r.queueMark(st.Status, mx, my))
	word = jsfmt.Upper(word)
	ww := r.M.Width(word, queue.wordSize, 600, captionSpacing)
	maxWord := w * 0.4
	if ww > maxWord {
		word = ellipsize(r.M, word, queue.wordSize, 600, maxWord, captionSpacing)
		ww = r.M.Width(word, queue.wordSize, 600, captionSpacing)
	}
	base := y + h/2 + capHeight(queue.nameSize)/2
	b.WriteString(textSVG(textRun{text: word, x: x + w - 8 - ww, baseline: y + h/2 + capHeight(queue.wordSize)/2,
		size: queue.wordSize, weight: 600, fill: wordFill, letterSpacing: captionSpacing}))
	nx := mx + queue.markR + 8
	room := x + w - 8 - ww - 8 - nx
	b.WriteString(r.plainText(ellipsize(r.M, st.Name, queue.nameSize, 600, room, 0), nx, base, queue.nameSize, 600, name, false))
	return b.String()
}

// queueMark draws the mark of a status, centred at cx, cy: a ring that
// waits, a ring with a dot that sends or checks, a tick, a cross, a
// dash for no check or skipped.
func (r Renderer) queueMark(s view.StepStatus, cx, cy float64) string {
	lcd := r.lcd()
	warn := r.layout().Colors.WarnColor()
	rr := queue.markR
	circle := func(fill, stroke string) string {
		out := `<circle cx="` + jsfmt.N(cx) + `" cy="` + jsfmt.N(cy) + `" r="` + jsfmt.N(rr) + `" fill="` + fill + `"`
		if stroke != "" {
			out += ` stroke="` + stroke + `" stroke-width="2"`
		}
		return out + `/>`
	}
	path := func(d, color string) string {
		return `<path d="` + d + `" fill="none" stroke="` + color + `" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>`
	}
	p := func(dx, dy float64) string { return jsfmt.N(cx+dx) + " " + jsfmt.N(cy+dy) }
	switch s {
	case view.StepDone:
		return circle(lcd.Level, "") + path("M"+p(-3, 0)+"L"+p(-1, 2.5)+"L"+p(3.2, -2.5), lcd.BG)
	case view.StepFailed:
		return circle(warn, "") + path("M"+p(-2.5, -2.5)+"L"+p(2.5, 2.5)+"M"+p(2.5, -2.5)+"L"+p(-2.5, 2.5), lcd.BG)
	case view.StepRunning, view.StepSent, view.StepChecking:
		return circle("none", lcd.Left) + `<circle cx="` + jsfmt.N(cx) + `" cy="` + jsfmt.N(cy) + `" r="2.5" fill="` + lcd.Left + `"/>`
	case view.StepUnchecked:
		return circle("none", lcd.Muted) + rect(cx-3, cy-1, 6, 2, 0, lcd.Muted)
	case view.StepSkipped:
		return circle("none", stripGrey)
	}
	return circle("none", stripGrey)
}
