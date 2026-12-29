// Package face is the face of a key as the config gives it, its named
// states, and the rules that pick and fill a face from a status output.
// Port of src/state.ts.
package face

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// Spec is a face as the config gives it: each field may be absent. A
// state's face replaces the key's own face field by field.
type Spec struct {
	// Icon is nil when absent. IconName is the built-in name, or "" for a
	// custom icon ({"d": ..., "filled": ..., "solid": ...}).
	Icon     *theme.Icon
	IconName string
	// Label and Sub are nil when absent. An empty string is present.
	Label, Sub *string
	// Tone is "" when absent, else a theme tone name.
	Tone string
	// Accent is "" when absent, else the key's own colour, "#RRGGBB".
	Accent string
	// Blink, only in a state, makes the key blink while it is in the
	// state: it swaps between the state's tone and the idle tone, at the
	// rate of the theme's blink object.
	Blink bool
	// BlinkSet tells that the state gives "blink", also as false: a
	// state of the config can then turn off the blink of a built-in
	// state.
	BlinkSet bool
}

// State is one named state of a key.
type State struct {
	Name string
	Face Spec
}

// States are a key's states in the order of the file. A name that is
// twice in the file keeps its first place and its last face, as
// JavaScript's JSON.parse does.
type States []State

// Lookup gives the face of a state.
func (s States) Lookup(name string) (Spec, bool) {
	for _, st := range s {
		if st.Name == name {
			return st.Face, true
		}
	}
	return Spec{}, false
}

// Merge gives a with each field that b has put over it.
func Merge(a, b Spec) Spec {
	if b.Icon != nil {
		a.Icon, a.IconName = b.Icon, b.IconName
	}
	if b.Label != nil {
		a.Label = b.Label
	}
	if b.Sub != nil {
		a.Sub = b.Sub
	}
	if b.Tone != "" {
		a.Tone = b.Tone
	}
	if b.Accent != "" {
		a.Accent = b.Accent
	}
	if b.BlinkSet {
		a.Blink = b.Blink
	} else if b.Blink {
		a.Blink = true
	}
	return a
}

// OutputLines gives the output's non-empty lines, trimmed. Line 0 picks
// the state; the rest fill {1}, {2}...
func OutputLines(stdout string) []string {
	var out []string
	for _, l := range strings.Split(stdout, "\n") {
		if l = jsfmt.Trim(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var (
	hasPlaceholder = regexp.MustCompile(`\{[0-9]+\}`)
	placeholder    = regexp.MustCompile(`\{([0-9]+)\}`)
)

// fill puts the output lines in the placeholders of a template. A
// template with placeholders that gives empty text gives nil.
func fill(template *string, lines []string) *string {
	if template == nil || !hasPlaceholder.MatchString(*template) {
		return template
	}
	out := placeholder.ReplaceAllStringFunc(*template, func(m string) string {
		i, err := strconv.Atoi(m[1 : len(m)-1])
		if err != nil || i >= len(lines) {
			return ""
		}
		return lines[i]
	})
	out = jsfmt.Trim(out)
	if out == "" {
		return nil
	}
	return &out
}

// Select gives the face for a status output: the key's own face, then
// the fields of the state that line 0 names, or its first word ("live 16"
// picks "live"), or else "default". A label whose placeholders are all
// empty falls back to the key's own label. A state's sub does not fall
// back: when it is empty, the face has no sub.
func Select(base Spec, states States, stdout string) view.Face {
	lines := OutputLines(stdout)
	state, _ := states.Lookup(SelectState(states, stdout))
	label := fill(state.Label, lines)
	if label == nil {
		label = fill(base.Label, lines)
	}
	var sub *string
	if state.Sub != nil {
		sub = fill(state.Sub, lines)
	} else {
		sub = fill(base.Sub, lines)
	}
	f := view.Face{Tone: FirstTone(state.Tone, base.Tone), Blink: state.Blink, Accent: state.Accent}
	if f.Accent == "" {
		f.Accent = base.Accent
	}
	f.Icon = state.Icon
	if f.Icon == nil {
		f.Icon = base.Icon
	}
	if label != nil {
		f.Label = *label
	}
	if sub != nil {
		f.Sub = *sub
	}
	return f
}

// SelectState gives the name of the state that a status output picks:
// line 0, or its first word, or else "default". It gives "" when the
// key has no such state.
func SelectState(states States, stdout string) string {
	if lines := OutputLines(stdout); len(lines) > 0 {
		name := lines[0]
		if _, ok := states.Lookup(name); ok {
			return name
		}
		word := name
		if i := strings.IndexFunc(name, jsfmt.IsSpace); i >= 0 {
			word = name[:i]
		}
		if _, ok := states.Lookup(word); ok {
			return word
		}
	}
	if _, ok := states.Lookup("default"); ok {
		return "default"
	}
	return ""
}

// FirstTone gives the first tone that is set, else "idle".
func FirstTone(tones ...string) string {
	for _, t := range tones {
		if t != "" {
			return t
		}
	}
	return "idle"
}
