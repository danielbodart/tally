package core

// The built-in names: the engine gives these actions and sources itself,
// on every deck, with no module. A module never gives them.
const (
	// Brightness is the action and the source of the deck's brightness.
	// The action takes "+N", "-N", a level from 0 to 100, or "toggle"
	// with an optional dim level. The source has the state "on" with the
	// field "level".
	Brightness = "deck.brightness"
	// PageShow shows the page with the id of its argument: "base" is the
	// config's own keys and dials.
	PageShow = "page.show"
	// PageBack shows the page before the last page.show.
	PageBack = "page.back"
	// PageSource is the source of the page that shows: the state is its
	// id, or "base".
	PageSource = "page"
	// ControlsNext shows the next controls of the strip; an argument
	// "-1" shows the controls before, "+2" two on. It stops at the first
	// and the last controls.
	ControlsNext = "controls.next"
	// ControlsFirst shows the first controls of the source that shows.
	ControlsFirst = "controls.first"
	// SurfaceFind makes the surface with the name of its argument easy to
	// find, until a person has it. The only one that does not act on the
	// deck.
	SurfaceFind = "surface.find"
)

// BuiltinActions are the names of the built-in actions.
func BuiltinActions() []string {
	return []string{Brightness, PageShow, PageBack, ControlsNext, ControlsFirst, SurfaceFind}
}

// BuiltinSources are the names of the built-in sources.
func BuiltinSources() []string { return []string{Brightness, PageSource} }

// IsBuiltinAction tells if the engine gives an action itself.
func IsBuiltinAction(name string) bool { return contains(BuiltinActions(), name) }

// IsBuiltinSource tells if the engine gives a source itself.
func IsBuiltinSource(name string) bool { return contains(BuiltinSources(), name) }

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
