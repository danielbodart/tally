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
	// Input takes a Touch, a Key, a Pointer or a Tilt. It is false when the app
	// ends with it. The Exit key never comes: the surface ends the app.
	Input(in any) bool
	// Close ends the app, once: it releases all that it holds. The surface
	// calls it at each end, also at the end of an app that ended itself.
	Close()
}

// Gamepad is a Session with a view.Page.Gamepad. The surface asks for the
// sticks after each Tilt, and shows them.
type Gamepad interface {
	Sticks() Sticks
	// Buzz tells how many short pulses a finger gets for what it just did.
	Buzz() int
}

// Sticks is what a gamepad page shows. Right and down are from 0 to 1, and
// left and up from 0 to -1.
type Sticks struct {
	X, Y           float64 // the view.TiltX and the view.TiltY
	ThumbX, ThumbY float64 // the view.ThumbStick
	Lit            byte    // the ID of the item that is down, or 0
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
	Page byte // the view.Page.Name of the page that shows, or 0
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
	X, Y        int
	Wheel, Pan  int // steps of a wheel: up, and to the right
	Taps, Holds int
	Buttons     byte // the hard buttons that are down: bit 0 left, bit 1 right
}

// Finger is a finger on the screen, at X and Y, in px. Down is false for none.
type Finger struct {
	Down bool
	X, Y int
}

// Tilt is the state of a gamepad (view.Page.Gamepad): the newest one tells
// all.
type Tilt struct {
	Keys uint16 // the keys that are down: bit 0 is the first Held key of the book
	// Fingers are the ones on the screen. A finger keeps its place here until
	// it lifts.
	Fingers [2]Finger
	// Right, Up and Out tell how far the right side, the top and the front of
	// the surface point up, in 1/1000 of the gravity. All 0 is not known.
	Right, Up, Out int
}
