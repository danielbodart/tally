package engine

import (
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/jsfmt"
)

// These types run on the engine loop only. A task gets a done function
// and calls it, on the loop, when it ends.

// serial runs a task once now, and once more after it if asked again
// while it ran: many requests while it runs give one more run, not many.
// Each run's done is called when the runs end.
type serial struct {
	task    func(done func())
	running bool
	again   bool
	waiters []func()
}

func newSerial(task func(done func())) *serial { return &serial{task: task} }

// run asks for a run. done may be nil.
func (s *serial) run(done func()) {
	if done != nil {
		s.waiters = append(s.waiters, done)
	}
	if s.running {
		s.again = true
		return
	}
	s.running = true
	s.loop()
}

func (s *serial) loop() {
	s.again = false
	s.task(func() {
		if s.again {
			s.loop()
			return
		}
		s.running = false
		w := s.waiters
		s.waiters = nil
		for _, f := range w {
			f()
		}
	})
}

// coalescer adds up encoder ticks while a send runs: when it ends, one
// send takes them all. The first tick sends at once. Ticks that add up to
// zero send nothing.
//
// It also takes targets: a position to go to, for the ChatMix wheel. A
// target drops the ticks before it, and only the newest target goes to
// aim. Ticks after a target go after it.
type coalescer struct {
	send    func(ticks int, done func())
	aim     func(target float64, done func())
	pending int
	target  float64
	aimed   bool // target waits
	running bool
}

// to asks to go to a target. Without aim, it does nothing.
func (c *coalescer) to(target float64) {
	if c.aim == nil {
		return
	}
	c.target, c.aimed, c.pending = target, true, 0
	if !c.running {
		c.drain()
	}
}

func newCoalescer(send func(ticks int, done func())) *coalescer { return &coalescer{send: send} }

func (c *coalescer) add(ticks int) {
	c.pending += ticks
	if !c.running {
		c.drain()
	}
}

func (c *coalescer) drain() {
	if c.aimed {
		c.running, c.aimed = true, false
		c.aim(c.target, c.drain)
		return
	}
	if c.pending == 0 {
		c.running = false
		return
	}
	c.running = true
	t := c.pending
	c.pending = 0
	c.send(t, c.drain)
}

// TurnArgv gives the turn command for a number of ticks: {direction} by
// the sign, {step} by the size (step times ticks, to 3 decimals).
func TurnArgv(template config.Argv, d config.Directions, step float64, ticks int) []string {
	direction := d.Right
	if ticks < 0 {
		direction = d.Left
		ticks = -ticks
	}
	amount := jsfmt.String(jsfmt.Round(step*float64(ticks)*1000) / 1000)
	out := make([]string, len(template))
	for i, a := range template {
		// One after the other, as the TS replaceAll calls: a direction word
		// that holds {step} gets the amount too.
		out[i] = strings.ReplaceAll(strings.ReplaceAll(a, "{direction}", direction), "{step}", amount)
	}
	return out
}
