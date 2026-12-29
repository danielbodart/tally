package core

import (
	"regexp"
	"strings"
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
