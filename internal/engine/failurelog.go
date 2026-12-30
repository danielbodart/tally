package engine

import (
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/module"
)

// failureLog logs a failed command: once, and again only when it says
// something new. A success clears it.
type failureLog struct {
	last string
}

// failure gives the log line of a failed action: see module.Failure.
func failure(what string, r core.Result) string { return module.Failure(what, r) }

// result takes the result of a run: a failure logs if it is new, and a
// success clears the last failure.
func (p *failureLog) result(log func(string), what string, r core.Result) {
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
