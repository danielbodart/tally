package render

import (
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/view"
)

// The work queue: an entry for each task of a press, as blocks 2 units
// wide (the size of a tile of a big list), left to right. Each block
// shows the state of its task (waiting, sending, sent, checking with
// what the check sees, done, no check or failed) on top, a mark and the
// name of the task, and a detail below: what the check sees, or why the
// task failed. While a task with a hint runs, the hint takes the place
// of the detail. The first block names the press at the right of its top
// line. A last block "+N" counts the entries that do not fit. A surface
// with pages shows the same blocks as rows: see Step.

var queue = struct {
	wordBase, nameBase, nameSize, wordSize, detailSize, markR float64
}{
	wordBase: 20, nameBase: 54, nameSize: 24, wordSize: 12, detailSize: 14, markR: 7,
}

func (r Renderer) queueBody(s view.Strip) string {
	var b strings.Builder
	b.WriteString(r.background())
	for i, st := range s.Steps[:s.Count] {
		title := ""
		if i == 0 {
			title = s.Title
		}
		x, h := float64(i*view.TileUnits*view.UnitWidth)+blockPadX, panelH-2*blockPadY
		b.WriteString(r.stepBlock(stepBox{x: x, y: blockPadY, w: float64(view.TileUnits*view.UnitWidth) - 2*blockPadX, h: h,
			word: queue.wordBase, name: queue.nameBase, detail: h - 11}, st, title))
	}
	if s.More > 0 && s.Count < view.BigTiles {
		b.WriteString(r.moreBlock(float64(s.Count*view.TileUnits*view.UnitWidth), s.More))
	}
	return b.String()
}

// Step gives one entry of the work queue as a row of width x height px. It
// is less high than a block of the strip, so its lines are nearer.
func (r Renderer) Step(st view.StepRow, width, height int) string {
	h := float64(height)
	return svg(num(width), num(height), r.stepBlock(stepBox{w: float64(width), h: h, word: 17, name: 41, detail: h - 10}, st.StripStep, st.Title))
}

// stepBox is the place of a block, and the baselines of its three lines
// from its top.
type stepBox struct{ x, y, w, h, word, name, detail float64 }

// stepBlock draws one entry.
func (r Renderer) stepBlock(at stepBox, st view.StripStep, title string) string {
	lcd := r.lcd()
	warn := r.layout().Colors.WarnColor()
	bx, by, w, h := at.x, at.y, at.w, at.h
	fill, edge := tileFill, ""
	name, word, wordFill := lcd.Text, "", lcd.Muted
	detail, detailFill := st.Detail, lcd.Muted
	switch st.Status {
	case view.StepPending:
		name, word = lcd.Muted, "waiting"
	case view.StepRunning:
		fill, word, edge = blockFill, "sending", lcd.Left
	case view.StepSent:
		fill, word, edge = blockFill, "sent", lcd.Left
	case view.StepChecking:
		fill, word, wordFill, edge = blockFill, "checking", lcd.Left, lcd.Left
	case view.StepDone:
		word, wordFill, edge = "done", lcd.Level, lcd.Level
	case view.StepUnchecked:
		word, detail = "sent", "no check"
	case view.StepFailed:
		fill, edge, word, wordFill, detailFill = blockFill, warn, "failed", warn, warn
	case view.StepSkipped:
		name, word = stripGrey, "skipped"
	}
	switch st.Status {
	case view.StepRunning, view.StepSent, view.StepChecking:
		// A hint tells the user what to do while the task runs: it is
		// the main line below the name, in the colour of the name.
		if st.Hint != "" {
			detail, detailFill = st.Hint, lcd.Text
		}
	}
	var b strings.Builder
	b.WriteString(rect(bx, by, w, h, 10, fill))
	if edge != "" {
		b.WriteString(outline(bx+1, by+1, w-2, h-2, 9, 2, edge))
	}
	b.WriteString(r.caps(word, bx+12, by+at.word, queue.wordSize, wordFill, false))
	if title != "" {
		ww := r.M.Width(jsfmt.Upper(word), queue.wordSize, 600, captionSpacing)
		room := w - 24 - ww - 10
		t := ellipsize(r.M, jsfmt.Upper(title), queue.wordSize, 600, room, captionSpacing)
		b.WriteString(r.caps(t, bx+w-12, by+at.word, queue.wordSize, lcd.Muted, true))
	}
	mx := bx + 12 + queue.markR
	b.WriteString(r.queueMark(st.Status, mx, by+at.name-capHeight(queue.nameSize)/2))
	nx := mx + queue.markR + 8
	b.WriteString(r.plainText(ellipsize(r.M, st.Name, queue.nameSize, 700, bx+w-12-nx, 0), nx, by+at.name, queue.nameSize, 700, name, false))
	if detail != "" {
		b.WriteString(r.plainText(ellipsize(r.M, detail, queue.detailSize, 500, w-24, 0), bx+12, by+at.detail, queue.detailSize, 500, detailFill, false))
	}
	return b.String()
}

// moreBlock draws "+N" for the entries that do not fit, in the 2 units
// that start at x.
func (r Renderer) moreBlock(x float64, n int) string {
	lcd := r.lcd()
	bx, by := x+blockPadX, blockPadY
	w, h := float64(view.TileUnits*view.UnitWidth)-2*blockPadX, panelH-2*blockPadY
	var b strings.Builder
	b.WriteString(rect(bx, by, w, h, 10, tileFill))
	b.WriteString(r.caps("more", bx+12, by+queue.wordBase, queue.wordSize, lcd.Muted, false))
	b.WriteString(r.plainText("+"+jsfmt.String(float64(n)), bx+12, by+queue.nameBase+8, 32, 700, lcd.Text, false))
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
