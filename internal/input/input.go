// Package input holds the deck's input events as the engine gets them:
// down and up of keys and dials, dial turns, strip taps and a lost deck.
// Each event has the time of its HID read, so that gestures with timing
// (long press, double press) can come later without a new event model.
// Today the engine acts on KeyDown, DialDown, DialTurn and StripTap only.
// Every kind but Lost wakes a sleeping deck.
package input

import "time"

// Kind tells what happened.
type Kind int

const (
	KeyDown Kind = iota
	KeyUp
	DialDown
	DialUp
	// DialTurn has the signed number of ticks in Ticks (negative is left).
	DialTurn
	// StripTap is a short touch of the LCD strip. Index is the segment
	// above dial 0..3. Today it acts as the press of that dial.
	StripTap
	// Lost tells that the deck went away. Held keys and dials are up.
	Lost
	// Touch is a touch of the strip that does not act: a long tap, a
	// swipe, or a tap outside the four segments. It only wakes a sleeping
	// deck. Index is -1.
	Touch
)

// Event is one input event. Index is the key (0..7), the dial (0..3) or
// the strip segment (0..3).
type Event struct {
	Kind  Kind
	Index int
	Ticks int
	// X is the place of a StripTap from the left of the strip, in px
	// (0 to 799). The controls of the strip find their block by it.
	X  int
	At time.Time
}
