package engine

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsfmt"
)

// TurnVars gives the vars of a turn for a number of ticks: {direction}
// by the sign, {step} by the size (step times ticks, to 3 decimals).
// core.Vars fills them one after the other, in the order of their
// names: a direction word that holds {step} gets the amount too.
func TurnVars(d config.Directions, step float64, ticks int) core.Vars {
	direction := d.Right
	if ticks < 0 {
		direction = d.Left
		ticks = -ticks
	}
	amount := jsfmt.String(jsfmt.Round(step*float64(ticks)*1000) / 1000)
	return core.Vars{"direction": direction, "step": amount}
}
