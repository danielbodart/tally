// Package core holds the contracts between the engine and the modules
// (Source, Handle, Action, Exec, Result, the refs and Vars), the
// composite actions (Executor: all, then, wait), Lane, and the small
// building blocks that the engine and the modules share: Serial,
// Coalescer and Debounce. It knows no device.
package core

// Serial and Coalescer run on one loop goroutine only. A task gets a done
// function and calls it, on the loop, when it ends.

// Serial runs a task once now, and once more after it if asked again
// while it ran: many requests while it runs give one more run, not many.
// Each run's done is called when the runs end.
type Serial struct {
	task    func(done func())
	running bool
	again   bool
	waiters []func()
}

// NewSerial gives a Serial for a task.
func NewSerial(task func(done func())) *Serial { return &Serial{task: task} }

// Run asks for a run. done may be nil.
func (s *Serial) Run(done func()) {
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

func (s *Serial) loop() {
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

// Coalescer adds up encoder ticks while a send runs: when it ends, one
// send takes them all. The first tick sends at once. Ticks that add up to
// zero send nothing.
//
// It also takes targets: a position to go to, for the ChatMix wheel. A
// target drops the ticks before it, and only the newest target goes to
// aim. Ticks after a target go after it.
type Coalescer struct {
	send    func(ticks int, done func())
	aim     func(target float64, done func())
	pending int
	target  float64
	aimed   bool // target waits
	running bool
}

// NewCoalescer gives a Coalescer that sends ticks with send and goes to
// a target with aim. aim may be nil: then To does nothing.
func NewCoalescer(send func(ticks int, done func()), aim func(target float64, done func())) *Coalescer {
	return &Coalescer{send: send, aim: aim}
}

// To asks to go to a target. Without aim, it does nothing.
func (c *Coalescer) To(target float64) {
	if c.aim == nil {
		return
	}
	c.target, c.aimed, c.pending = target, true, 0
	if !c.running {
		c.drain()
	}
}

// Add adds ticks: a negative number turns left.
func (c *Coalescer) Add(ticks int) {
	c.pending += ticks
	if !c.running {
		c.drain()
	}
}

func (c *Coalescer) drain() {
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
