package engine

import "github.com/danielbodart/tally/look/view"

// The page "Progress" of a player: the work queue (work.go), one row for
// each entry. It is there while the queue shows. The press of a source on
// the player opens it, and its end shows the page before it again.
//
// The player does not tell when a person swipes to another page. It does not
// need to: only the opening changes the turn of the book. At the end, the
// page goes from the book, so a player that still shows it goes to the page
// Open, and a player on another page stays there.

const (
	// progressPage is the name of the page: see appPage.
	progressPage = appPage - 1
	// rowSize is the height of a row: workPlaces rows are one screen.
	rowSize = screenH / workPlaces
)

// progress is the page "Progress" of one player.
type progress struct {
	on bool
	// back is the name of the page to show at the end, when the player
	// opened the page by itself.
	back byte
}

// followWork shows each change of the work queue.
func (p *player) followWork() {
	p.progress.on = len(p.e.work.shown().entries) > 0
	if !p.progress.on && p.open == progressPage {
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

// progressView gives the page.
func (p *player) progressView() view.Page {
	w := &p.e.work
	shown := w.shown()
	pg := view.Page{Name: progressPage, Title: "Progress"}
	row := func(s view.StepRow, runs bool) {
		n := len(pg.Items)
		it := view.Item{Y: n * rowSize, W: view.BookWidth, H: rowSize, Step: &s, Waiting: runs}
		if w.ended {
			it.ID = byte(n + 1) // a tap closes the page
		}
		pg.Items = append(pg.Items, it)
	}
	for i, en := range shown.entries {
		s := view.StepRow{StripStep: en.step()}
		if i == 0 {
			s.Title = w.run.title
		}
		row(s, en.status == view.StepRunning)
	}
	if shown.more > 0 {
		row(view.StepRow{More: shown.more}, false)
	}
	return pg
}
