package engine

import (
	"strings"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsfmt"
)

// reporter logs a failed command: once, and again only when it says
// something new. A success clears it.
type reporter struct {
	last string
}

// failure gives the log line of a failed action: its name (for a
// command, the command as a shell shows it), its code and the last
// line of its stderr, if any.
func failure(what string, r core.Result) string {
	msg := what + ": " + r.Name + " exited " + jsfmt.String(float64(r.Code))
	if s := jsfmt.Trim(r.Stderr); s != "" {
		msg += ": " + s[strings.LastIndexByte(s, '\n')+1:]
	}
	return msg
}

// result takes the result of a run: a failure logs if it is new, and a
// success clears the last failure.
func (p *reporter) result(log func(string), what string, r core.Result) {
	if r.Code == 0 {
		p.last = ""
		return
	}
	msg := failure(what, r)
	if msg != p.last {
		log(msg)
	}
	p.last = msg
}
