package engine

import (
	"slices"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/look/view"
)

// The page "Progress" of a player: the work queue, one row for each entry.
// It is there while a press runs, for a short time after a good end, and
// after a failure as long as the work queue has it. The press of a source on
// the player opens it, and its end shows the page before it again.
//
// The player does not tell when a person swipes to another page. It does not
// need to: only the opening changes the turn of the book. At the end, the
// page goes from the book, so a player that still shows it goes to the page
// Open, and a player on another page stays there.

const (
	// progressPage is the name of the page: see appPage.
	progressPage = appPage - 1
	// rowSize is the height of a row: four rows are one screen.
	rowSize = 73
	// doneFor is how long the page stays after a good end.
	doneFor = 1500 * time.Millisecond
)

// progress is the page "Progress" of one player.
type progress struct {
	on bool
	// back is the name of the page to show at the end, when the player
	// opened the page by itself.
	back  byte
	timer clock.Timer
}

// followWork shows each change of the work queue.
func (p *player) followWork() {
	p.stopProgress()
	w := &p.e.work
	p.progress.on = w.run != nil
	if w.ended && !w.failed {
		run := w.run
		p.progress.timer = p.e.after(doneFor, func() {
			if w.run == run {
				p.endProgress()
			}
		})
	}
	if !p.progress.on {
		p.endProgress()
	}
	p.show()
}

func (p *player) stopProgress() {
	if p.progress.timer != nil {
		p.progress.timer.Stop()
		p.progress.timer = nil
	}
}

// endProgress takes the page away.
func (p *player) endProgress() {
	p.progress.on = false
	if p.open == progressPage {
		p.open = p.progress.back
	}
	p.show()
}

// openProgress opens the page after a press on the page from.
func (p *player) openProgress(from byte) {
	if p.cfg.ProgressPage || !p.progress.on {
		return
	}
	p.progress.back, p.open = from, progressPage
	p.turn++
	p.show()
}

// progressView gives the page. The entry that runs is always on the first
// screen: when not all entries fit, the ones that ended well come last, and
// the ones that wait before them.
func (p *player) progressView() view.Page {
	w := &p.e.work
	pg := view.Page{Name: progressPage, Title: "Progress"}
	entries := w.entries()
	if len(entries)*rowSize > screenH {
		slices.SortStableFunc(entries, func(a, b workEntry) int { return workRank(a.status) - workRank(b.status) })
	}
	for i, en := range entries {
		it := view.Item{Y: i * rowSize, W: view.BookWidth, H: rowSize,
			Step: &view.StepRow{StripStep: view.StripStep{Name: en.label, Status: en.status, Detail: en.detail, Hint: en.hint}}}
		if i == 0 {
			it.Step.Title = w.run.title
		}
		if w.ended {
			it.ID = byte(i + 1) // a tap closes the page
		}
		pg.Items = append(pg.Items, it)
	}
	return pg
}
