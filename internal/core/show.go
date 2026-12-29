package core

import (
	"regexp"
	"strings"

	"github.com/danielbodart/tally/internal/state"
)

var plain = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// Show gives a command as a shell would show it, for the log: an argument
// with other characters goes in single quotes, as
// audio-switch 'Arctis Nova 3X'.
func Show(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if plain.MatchString(a) {
			out[i] = a
		} else {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}

// TextField is the field that holds the whole output of a command, until
// the state model reads named fields from it.
//
// TODO(step 4): the command module parses the output into a name and
// fields, and this field goes.
const TextField = "text"

// TextState gives the state of a command's output: the whole output in
// TextField.
func TextState(stdout string) state.State {
	return state.State{Values: map[string]string{TextField: stdout}}
}

// TextOf gives the output that TextState keeps, or "".
func TextOf(s *state.State) string {
	if s == nil {
		return ""
	}
	return s.Values[TextField]
}
