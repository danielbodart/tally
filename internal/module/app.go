package module

import (
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/look/view"
)

// App is something that a person opens on a surface with pages, such as a
// trackpad. While it is open, it has the screen, and it gets the input.
type App struct {
	// Name is a full name, such as "hid.trackpad".
	Name string
	// Needs is what the surface must have.
	Needs core.Caps
	// Open starts the app on a surface. The app gives each new book to
	// show, the first one before Open returns. A hard key that is in the
	// book goes to the app. Open and the session run on the loop.
	Open func(h Host, show func(view.Book)) (Session, error)
}

// Session is an app that is open on one surface.
type Session interface {
	// Input takes a Touch, a Key or a Pointer. It is false when the app
	// ends with it. The Exit key never comes: the surface ends the app.
	Input(in any) bool
	// Close ends the app, once: it releases all that it holds. The surface
	// calls it at each end, also at the end of an app that ended itself.
	Close()
}

// Touch is a tap or a hold of an item of a page.
type Touch struct {
	Page, Item byte // view.Page.Name and view.Item.ID
	Hold       bool
}

// Key is an event of a hard key.
type Key struct {
	Code uint16 // the Linux key code
	Kind KeyKind
}

// KeyKind is what a hard key does.
type KeyKind byte

const (
	KeyPress KeyKind = iota + 1
	KeyHold
	// KeyRepeat comes again and again while a key is down, for a key that
	// repeats. KeyRelease comes at its end.
	KeyRepeat
	KeyRelease
)

// Pointer is what changed on a trackpad.
type Pointer struct {
	X, Y, Wheel int
	Taps, Holds int
	Buttons     byte // the hard buttons that are down: bit 0 left, bit 1 right
}
