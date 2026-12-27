package engine

import (
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/provider"
)

// reporter logs a failed command: once, and again only when it says
// something new. A success clears it.
type reporter struct {
	last string
}

// failure gives the log line of a failed command: the last line of its
// stderr, if any.
func failure(what string, argv []string, r provider.Result) string {
	msg := what + ": " + provider.Show(argv) + " exited " + jsfmt.String(float64(r.Code))
	if s := jsfmt.Trim(r.Stderr); s != "" {
		msg += ": " + s[strings.LastIndexByte(s, '\n')+1:]
	}
	return msg
}

// result takes the result of a run: a failure logs if it is new, and a
// success clears the last failure.
func (p *reporter) result(log func(string), what string, argv []string, r provider.Result) {
	if r.Code == 0 {
		p.last = ""
		return
	}
	msg := failure(what, argv, r)
	if msg != p.last {
		log(msg)
	}
	p.last = msg
}
