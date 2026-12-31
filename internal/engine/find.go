package engine

import (
	"context"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/core"
)

// The "find me" alert of a player is built in: the action
// core.SurfaceFind. It runs until a person has the player, so its key
// shows that it runs, as for each other action. A second press ends it.

// NoLink tells why a player is not there, as well as tally knows it.
const NoLink = "no link: the remote sleeps, is off or is out of reach"

// findFor is the longest time of an alert.
const findFor = time.Minute

var (
	noLink       = core.Result{Code: 1, Stderr: NoLink}
	startedAgain = core.Result{Code: 1, Stderr: "the remote started again"}
	notFound     = core.Result{Code: 1, Stderr: "nobody found it"}
)

// alert is an alert that runs, and the action that waits for its end.
type alert struct {
	limit  clock.Timer
	unpark func()
	done   chan core.Result // has room for the one result
}

func (a *alert) end(r core.Result) {
	a.unpark()
	a.done <- r
}

// find starts the alert, or ends the one that runs.
func (p *player) find(a *alert) {
	switch {
	case p.alert != nil:
		p.endFind(core.Result{})
		a.end(core.Result{})
	case !p.there:
		a.end(noLink)
	default:
		p.alert = a
		a.limit = p.e.after(findFor, func() { p.findEnded(a, notFound) })
		p.out.Find(true)
	}
}

// findEnded ends an alert if it still runs.
func (p *player) findEnded(a *alert, r core.Result) {
	if p.alert == a {
		p.endFind(r)
	}
}

func (p *player) endFind(r core.Result) {
	a := p.alert
	if a == nil {
		return
	}
	p.alert = nil
	a.limit.Stop()
	p.out.Find(false)
	a.end(r)
}

// findAction is the action core.SurfaceFind.
type findAction struct{ e *Engine }

func (f findAction) Do(ctx context.Context, _ core.Exec, args []string) core.Result {
	if len(args) != 1 {
		return core.Result{Code: 2, Stderr: core.SurfaceFind + " needs one argument: the name of a surface"}
	}
	a := &alert{done: make(chan core.Result, 1)}
	var on *player
	unpark := f.e.postParked(func(unpark func()) {
		a.unpark = unpark
		if ctx.Err() != nil {
			return
		}
		for _, p := range f.e.players {
			if p.cfg.Name == args[0] {
				on = p
				p.find(a)
				return
			}
		}
		a.end(core.Result{Code: 1, Stderr: "this tally does not start the surface " + args[0]})
	})
	select {
	case r := <-a.done:
		return r
	case <-ctx.Done():
		unpark()
		// A newer press took the work queue. If it is the same key again, it
		// ends the alert and must not start another one: so it comes first.
		f.e.post(func() {
			if on != nil {
				f.e.after(sameMoment, func() { on.findEnded(a, core.Result{}) })
			}
		})
		return core.Result{Code: 1, Stderr: "stopped"}
	}
}
