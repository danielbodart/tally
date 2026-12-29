package engine

import (
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/jsfmt"
)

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
