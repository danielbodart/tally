package render

import (
	"strings"

	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/view"
)

// text is a panel of fixed text, in the rows of the list panel: the
// caption on top, the text at the place of the cursor's item, and the
// hint below it.
func (r Renderer) text(t view.Text) string {
	lcd := r.lcd()
	maxW := panelW - 2*editor.padX
	var b strings.Builder
	if t.Caption != "" {
		b.WriteString(r.editorCaption(t.Caption, editor.padX, editor.captionBase, lcd.Muted, false))
	}
	if t.Text != "" {
		b.WriteString(r.plainText(ellipsize(r.M, t.Text, editor.curSize, 700, maxW, 0), editor.padX, editor.curBase, editor.curSize, 700, lcd.Text, false))
	}
	if t.Hint != "" {
		b.WriteString(r.plainText(ellipsize(r.M, t.Hint, editor.rowSize, 500, maxW, 0), editor.padX, editor.nextBase, editor.rowSize, 500, lcd.Muted, false))
	}
	return b.String()
}

// list is the panel of a list dial. It has the rows of the
// configuration mode's lists (wheel): the caption and the place of the
// cursor ("3/12") on top, then the item before the cursor, the item at
// the cursor large, and the item after it. A bar marks the cursor: in
// the level colour on the item now, in amber while the cursor is on
// another item (a press selects it). A dot in the level colour marks the
// item now, or with HasLive each item that is live.
func (r Renderer) list(l view.List) string {
	prevDot, curDot, nextDot := l.PrevNow, l.CurNow, l.NextNow
	if l.HasLive {
		prevDot, curDot, nextDot = l.PrevLive, l.CurLive, l.NextLive
	}
	lcd := r.lcd()
	right := panelW - editor.padX
	var b strings.Builder
	b.WriteString(r.editorCaption(l.Caption, editor.padX, editor.captionBase, lcd.Muted, false))
	if l.Count == 0 {
		b.WriteString(r.plainText(ellipsize(r.M, jsfmt.Upper(l.Empty), editor.curSize, 700, right-editor.padX, 0),
			editor.padX, editor.curBase, editor.curSize, 700, lcd.Muted, false))
		return b.String()
	}
	count := jsfmt.String(float64(l.Index+1)) + "/" + jsfmt.String(float64(l.Count))
	b.WriteString(r.plainText(count, right, editor.captionBase, editor.captionSize, 600, lcd.Muted, true))
	nowDot := func(cx, cy float64) string {
		return `<circle cx="` + jsfmt.N(cx) + `" cy="` + jsfmt.N(cy) + `" r="4" fill="` + lcd.Level + `"/>`
	}
	row := func(text string, baseline float64, now bool) {
		if text == "" {
			return
		}
		maxW := right - editor.padX
		if now {
			maxW -= 12
		}
		b.WriteString(r.plainText(ellipsize(r.M, text, editor.rowSize, 500, maxW, 0), editor.padX, baseline, editor.rowSize, 500, lcd.Muted, false))
		if now {
			b.WriteString(nowDot(panelW-10, baseline-5))
		}
	}
	row(l.Prev, editor.prevBase, prevDot)
	bar := lcd.Right
	if l.CurNow {
		bar = lcd.Level
	}
	b.WriteString(`<rect x="` + jsfmt.String(editor.barX) + `" y="` + jsfmt.String(editor.barY) + `" width="` + jsfmt.String(editor.barW) +
		`" height="` + jsfmt.String(editor.barH) + `" rx="` + jsfmt.String(editor.barW/2) + `" fill="` + bar + `"/>`)
	maxW := right - editor.padX
	if curDot {
		maxW -= 14
	}
	b.WriteString(r.plainText(ellipsize(r.M, l.Cur, editor.curSize, 700, maxW, 0), editor.padX, editor.curBase, editor.curSize, 700, lcd.Text, false))
	if curDot {
		b.WriteString(nowDot(panelW-12, editor.curBase-8))
	}
	row(l.Next, editor.nextBase, nextDot)
	return b.String()
}
