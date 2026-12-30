// Package face is the face of a key as the config gives it, its named
// states, and the rules that pick and fill a face from a state: the
// state's name picks the face state, and its fields fill {field}.
package face

import (
	"regexp"

	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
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
	// IconColor is "" when absent, else the colour of the icon,
	// "#RRGGBB", over the colour of the tone: a brand colour of a logo
	// when its source is live.
	IconColor string
	// Blink, only in a state, makes the key blink while it is in the
	// state: it swaps between the state's tone and the idle tone, at the
	// rate of the theme's blink object.
	Blink bool
	// BlinkSet tells that the state gives "blink", also as false: a
	// state of the config can then turn off the blink of a built-in
	// state.
	BlinkSet bool
	// Image, only on a key's own face, is the URL of an image behind
	// the face, such as "{art}". "" is no image.
	Image string
	// ImageOverlay is the opacity of the black over the image, 0..1.
	ImageOverlay float64
}

// DefaultImageOverlay is the ImageOverlay of a face that gives none.
const DefaultImageOverlay = 0.55

// State is one named state of a key.
type State struct {
	Name string
	Face Spec
}

// States are a key's states in the order of the file. A name that is
// twice in the file keeps its first place and its last face, as
// JavaScript's JSON.parse does.
type States []State

// These states, and a state that is Busy, such as a camera that starts, have
// a face with no entry in the config, so that all that runs looks the same:
// the word RUNNING in the tone of all that runs.
const (
	// RunningState is the state of a key while its own press runs.
	RunningState = "running"
	// WarmingState is the state of a device on its way to on, such as a
	// projector.
	WarmingState = "warming"
)

func builtIn(s state.State) (Spec, bool) {
	if s.Name != RunningState && s.Name != WarmingState && !s.Busy {
		return Spec{}, false
	}
	word := view.RunningWord
	return Spec{Sub: &word, Tone: theme.RunningTone}, true
}

// Lookup gives the face that the config has for a state.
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
	if b.IconColor != "" {
		a.IconColor = b.IconColor
	}
	if b.BlinkSet {
		a.Blink = b.Blink
	} else if b.Blink {
		a.Blink = true
	}
	return a
}

// placeholder is a field in a template: {level}, {source}.
var placeholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_.-]*)\}`)

// Positional is a placeholder of the old schema: {1}, {2}. The config
// refuses it.
var Positional = regexp.MustCompile(`\{[0-9]+\}`)

// Fill puts the fields of a state in the placeholders of a template. A
// field that is not there gives "". The result is trimmed.
func Fill(template string, s state.State) string {
	if !placeholder.MatchString(template) {
		return template
	}
	return jsfmt.Trim(placeholder.ReplaceAllStringFunc(template, func(m string) string {
		return s.Values[m[1:len(m)-1]]
	}))
}

// fill fills a template. A template with placeholders that gives empty
// text gives nil.
func fill(template *string, s state.State) *string {
	if template == nil || !placeholder.MatchString(*template) {
		return template
	}
	out := Fill(*template, s)
	if out == "" {
		return nil
	}
	return &out
}

// Select gives the face for a state: the key's own face, then the
// fields of the state that the state's name picks, or else "default".
// A label whose placeholders are all empty falls back to the key's own
// label. A state's sub does not fall back: when it is empty, the face
// has no sub. The image is not in the face: see Image.
func Select(base Spec, states States, s state.State) view.Face {
	name := SelectState(states, s)
	st, ok := states.Lookup(name)
	if !ok {
		st, _ = builtIn(s)
	}
	label := fill(st.Label, s)
	if label == nil {
		label = fill(base.Label, s)
	}
	var sub *string
	if st.Sub != nil {
		sub = fill(st.Sub, s)
	} else {
		sub = fill(base.Sub, s)
	}
	f := view.Face{Tone: FirstTone(st.Tone, base.Tone), Blink: st.Blink, Accent: st.Accent}
	if f.Accent == "" {
		f.Accent = base.Accent
	}
	f.IconColor = st.IconColor
	if f.IconColor == "" {
		f.IconColor = base.IconColor
	}
	f.Icon = st.Icon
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

// Image gives the URL of the image of a face for a state: the key's
// Image, filled. "" is no image.
func Image(base Spec, s state.State) string {
	if base.Image == "" {
		return ""
	}
	return Fill(base.Image, s)
}

// SelectState gives the name of the state that a state picks: its name,
// or else "default". It gives "" when the key has no such state. A
// built-in state wins over "default".
func SelectState(states States, s state.State) string {
	if s.Name != "" {
		if _, ok := states.Lookup(s.Name); ok {
			return s.Name
		}
		if _, ok := builtIn(s); ok {
			return s.Name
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
