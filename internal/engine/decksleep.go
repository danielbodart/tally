package engine

import (
	"strconv"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/input"
	"github.com/danielbodart/tally/internal/state"
)

// The sleep: while the source of the config's "sleep" has its state
// (the display module's "display" is "off"), the deck is off too
// (brightness 0). Any input on the deck then only wakes it, and does not
// act. The core knows no display: it watches a source by name.
//
// After a wake by the deck, a quiet time swallows input, so the rest of
// the waking touch (the release, more turn steps) does not act. It lasts
// QuietMs from the waking input. While dial turns come, it lasts until
// QuietGapMs after the last turn step, but not past QuietMaxMs from the
// wake. A push that the sleep or the quiet swallowed also swallows its
// release, whenever it comes.
//
// A wake by the source (the display comes on with the mouse or the
// keyboard) has no quiet time. A press on the deck also wakes GNOME,
// because the kernel sees the deck as a keyboard: the display then comes
// on during the quiet time of the deck's wake, and the quiet time stays.

// sleep is the state of the sleep. The zero sleep is awake.
type sleep struct {
	asleep bool
	// quiet tells that a wake by the deck swallows input until until.
	quiet       bool
	woke, until time.Time
	// keys and dials hold the pushes that were swallowed, so that their
	// releases are swallowed too.
	keys  [config.KeyCount]bool
	dials [config.DialCount]bool
}

// startSleep watches the source of the sleep, if the config has one.
// The watch ends with the bindings at the stop.
func (d *deck) startSleep() {
	q := d.e.cfg.Sleep
	if !q.IsSet() {
		return
	}
	d.e.watch(q.Source, func(s state.State) { d.follow(s.Name) })
}

// follow takes a new state of the sleep's source: the deck sleeps in the
// sleep's state, and wakes in any other. The log tells the state, for
// example "deck sleeps: the display is off".
func (d *deck) follow(name string) {
	q := d.e.cfg.Sleep
	s := &d.sleep
	why := "the " + q.Source.String() + " is " + name
	if name == "" {
		why = "the " + q.Source.String() + " is not " + q.State
	}
	if name == q.State {
		if s.asleep {
			return
		}
		// The configuration mode saves and ends, as on a lost deck.
		if d.mode != nil {
			d.leave(true, why)
		}
		// A chord dial that is down cannot press at its release.
		d.holds = [config.DialCount]hold{}
		// A key hold ends without its action; its release does nothing.
		d.stopGestures(true)
		s.asleep, s.quiet = true, false
		d.surface.SetAsleep(true)
		// The blink and the rings stop, so that no timer runs while the deck sleeps.
		d.syncBlink()
		d.syncLaps()
		d.e.log("deck sleeps: " + why)
		return
	}
	if !s.asleep {
		// Already awake, perhaps by the deck: its quiet time stays.
		return
	}
	s.asleep = false
	d.surface.SetAsleep(false)
	d.syncBlink()
	d.syncLaps()
	d.e.log("deck wakes: " + why)
}

// swallow tells if an input event must not act: while the deck sleeps
// (the event wakes it), in the quiet time after a wake by the deck, and
// for the release of a push that was swallowed.
func (d *deck) swallow(ev input.Event) bool {
	s := &d.sleep
	q := d.e.cfg.Sleep
	now := d.e.now()
	if s.asleep {
		s.asleep, s.quiet = false, true
		s.woke, s.until = now, now.Add(ms(q.QuietMs))
		s.extend(ev, now, q)
		s.mark(ev)
		d.surface.SetAsleep(false)
		d.syncBlink()
		d.syncLaps()
		d.e.log("deck wakes: " + cause(ev))
		return true
	}
	if s.quiet {
		if now.Before(s.until) {
			s.extend(ev, now, q)
			s.mark(ev)
			return true
		}
		s.quiet = false
	}
	i := ev.Index
	switch ev.Kind {
	case input.KeyDown, input.KeyUp:
		if i >= 0 && i < len(s.keys) && s.keys[i] {
			// A new push means that the release was lost.
			s.keys[i] = false
			return ev.Kind == input.KeyUp
		}
	case input.DialDown, input.DialUp:
		if i >= 0 && i < len(s.dials) && s.dials[i] {
			s.dials[i] = false
			return ev.Kind == input.DialUp
		}
	}
	return false
}

// extend makes the quiet time last until QuietGapMs after a turn step,
// but not past QuietMaxMs from the wake.
func (s *sleep) extend(ev input.Event, now time.Time, q config.Sleep) {
	if ev.Kind != input.DialTurn {
		return
	}
	end := now.Add(ms(q.QuietGapMs))
	if limit := s.woke.Add(ms(q.QuietMaxMs)); end.After(limit) {
		end = limit
	}
	if end.After(s.until) {
		s.until = end
	}
}

// mark keeps a swallowed push, so that its release is swallowed too. A
// swallowed release needs nothing more.
func (s *sleep) mark(ev input.Event) {
	i := ev.Index
	switch ev.Kind {
	case input.KeyDown, input.KeyUp:
		if i >= 0 && i < len(s.keys) {
			s.keys[i] = ev.Kind == input.KeyDown
		}
	case input.DialDown, input.DialUp:
		if i >= 0 && i < len(s.dials) {
			s.dials[i] = ev.Kind == input.DialDown
		}
	}
}

// forget drops the swallowed pushes: the deck is gone, so all are up.
func (s *sleep) forget() {
	s.keys = [config.KeyCount]bool{}
	s.dials = [config.DialCount]bool{}
}

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

// cause names the input of a wake, for the log.
func cause(ev input.Event) string {
	n := strconv.Itoa(ev.Index)
	switch ev.Kind {
	case input.KeyDown, input.KeyUp:
		return "key " + n
	case input.DialDown, input.DialUp:
		return "dial " + n + " push"
	case input.DialTurn:
		return "dial " + n + " turn"
	case input.StripTap:
		return "strip tap " + n
	}
	return "strip touch"
}
