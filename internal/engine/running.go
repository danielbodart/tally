package engine

import (
	"time"

	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// A key that runs: tally waits, for a press of the key that is slow or for a
// device, such as a camera that starts or a projector that warms up. Each
// surface shows it the same way: the word RUNNING (face.RunningState), one
// colour (theme.RunningTone), the dot of the theme, and a ring that laps
// round the edge. The word and the ring come together, busyFrom after the
// start of a press, so a fast command does not flicker. A hold, a fade or a
// failure on the key wins over them.

const (
	// busyFrom is the time after which a press that still runs shows.
	busyFrom = 200 * time.Millisecond
	// busyLap is the time of one lap of the ring. It starts at the top
	// centre and goes clockwise. A player draws the ring by itself, with the
	// same time: lap_us in remote/src/player.zig.
	busyLap = time.Second
	// minRing is the ring at the start of a lap: only the faint track.
	minRing = 0.0001
)

// lapAt gives the ring of a wait that shows for a time, more than 0 and less
// than 1.
func lapAt(d time.Duration) float64 {
	return max(float64(d%busyLap)/float64(busyLap), minRing)
}

// begin tells that a press of the key starts.
func (c *keyModel) begin() {
	c.running++
	if c.running > 1 {
		return
	}
	gen := c.runGen
	c.runTimer = c.e.after(busyFrom, func() {
		if gen == c.runGen {
			c.runs = true
			c.draw()
		}
	})
}

// end tells that a press of the key ended.
func (c *keyModel) end() {
	c.running--
	if c.running > 0 {
		return
	}
	c.runGen++
	c.runTimer.Stop()
	if c.runs {
		c.runs = false
		c.draw()
	}
}

// showsRunning tells that the ring goes round the key. f is its face.
func (c *keyModel) showsRunning(f view.Face) bool {
	return !f.Warn && f.Hold == 0 && (c.runs || c.now.Busy || f.Tone == theme.RunningTone)
}
