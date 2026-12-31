package engine

import "github.com/danielbodart/tally/look/view"

// The page "Progress" of a player: the work queue (work.go), one row for
// each entry. It is there while the queue shows. A press of the player that
// takes the queue opens it, and its end shows the page before it again.
//
// The player does not tell when a person swipes to another page. It does not
// need to: only the opening changes the turn of the book. At the end, the
// page goes from the book, so a player that still shows it goes to the page
// Open, and a player on another page stays there.

const (
	// progressPage is the name of the page: see appPage.
	progressPage = appPage - 1
	// workRing is the ring of all the rows that run, as on the deck.
	workRing = 1
	// rowSize is the height of a row: workPlaces rows are one screen.
	rowSize = screenH / workPlaces
)

// progress is the page "Progress" of one player.
type progress struct {
	// back is the name of the page to show at the end, when the player
	// opened the page by itself.
	back byte
	// mine is the last press of the player that took the work queue.
	mine *press
}

// working tells that the work queue shows, and so the page is there.
func (p *player) working() bool { return len(p.e.work.shown().entries) > 0 }

// followWork shows each change of the work queue.
func (p *player) followWork() {
	if !p.working() && p.open == progressPage {
		p.open = p.progress.back
	}
	p.show()
}

// follow opens the page for a press of the player that took the work queue,
// once. from is the name of the page of the press, or 0 for a hard key.
func (p *player) follow(pr *press, from byte) {
	g := &p.progress
	if p.e.work.run != pr || g.mine == pr {
		return
	}
	g.mine = pr
	if p.cfg.ProgressPage || !p.working() || p.app != nil {
		return
	}
	if p.open != progressPage {
		g.back = p.open
	}
	if from != 0 {
		g.back = from
	}
	p.open = progressPage
	p.turn++
	p.show()
}

// works tells that a press of the player runs in the work queue: its display
// stays on.
func (p *player) works() bool {
	w := &p.e.work
	return w.run != nil && w.run == p.progress.mine && !w.ended
}

// progressView gives the page.
func (p *player) progressView() view.Page {
	w := &p.e.work
	shown := w.shown()
	pg := view.Page{Name: progressPage, Title: "Progress", Top: shown.top * rowSize}
	for i, en := range shown.entries {
		it := view.Item{Y: i * rowSize, W: view.BookWidth, H: rowSize, Step: &view.StepRow{StripStep: en.step()},
			Running: en.status == view.StepRunning, Ring: workRing}
		if i == shown.top {
			it.Step.Title = w.run.title
		}
		pg.Items = append(pg.Items, it)
	}
	return pg
}
