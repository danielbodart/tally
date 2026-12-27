// Package streamdeck drives an Elgato Stream Deck + over HID, with the Go
// standard library only. It is written so that it can become a library
// of its own: no package state, no init work, a small API.
//
// It takes JPEG bytes for keys and LCD regions; it has no image scaling,
// no fonts, no JPEG encoder and no timing logic. Events come in one
// ordered channel that never drops an event.
package streamdeck

import (
	"image"
	"image/color"
	"time"
)

// Model is a supported deck model.
type Model struct {
	Name      string
	VendorID  uint16
	ProductID uint16
	// Keys in rows of Columns, each KeySize x KeySize px.
	Keys, Columns, KeySize int
	Dials                  int
	// Strip is the LCD strip size, 0 x 0 if none.
	Strip image.Point
}

// Plus is the Stream Deck + (USB 0fd9:0084).
var Plus = Model{
	Name: "Stream Deck +", VendorID: 0x0fd9, ProductID: 0x0084,
	Keys: 8, Columns: 4, KeySize: 120, Dials: 4, Strip: image.Pt(800, 100),
}

// Info tells about one deck on the system.
type Info struct {
	Model  Model
	Path   string // the device node, as /dev/hidraw3
	Serial string
}

// EventKind tells what happened.
type EventKind int

const (
	KeyDown EventKind = iota
	KeyUp
	DialDown
	DialUp
	// DialTurn: Ticks is signed, and one event can carry more than one tick.
	DialTurn
	// Tap is a short touch of the strip at Pos.
	Tap
	// LongTap is a long touch of the strip at Pos.
	LongTap
	// Swipe goes from Pos to End.
	Swipe
)

// Event is one input event. Index is the key or the dial. Points are in
// the strip's pixels.
type Event struct {
	Kind     EventKind
	Index    int
	Ticks    int
	Pos, End image.Point
	// At is the time of the HID read.
	At time.Time
}

// Transport moves HID reports. The Linux transport uses /dev/hidraw.
type Transport interface {
	// Read blocks for the next input report.
	Read() ([]byte, error)
	Write(report []byte) error
	GetFeature(id byte) ([]byte, error)
	SetFeature(report []byte) error
	Close() error
}

// Deck is one open deck.
type Deck struct{}

// New makes a Deck on a transport (for tests and other systems).
func New(t Transport, info Info) (*Deck, error) {
	panic("streamdeck.New: not implemented yet (unit U1)")
}

// Info tells which deck this is.
func (d *Deck) Info() Info { panic("streamdeck: not implemented yet (unit U1)") }

// Events gives the input events in order. It never drops an event. It
// closes on a read error or on Close.
func (d *Deck) Events() <-chan Event { panic("streamdeck: not implemented yet (unit U1)") }

// Err tells why Events closed: nil after Close.
func (d *Deck) Err() error { panic("streamdeck: not implemented yet (unit U1)") }

// Close closes the deck. It does not clear the screens. A second Close
// does nothing.
func (d *Deck) Close() error { panic("streamdeck: not implemented yet (unit U1)") }

// SetKeyJPEG shows a JPEG of KeySize x KeySize on a key.
func (d *Deck) SetKeyJPEG(key int, jpeg []byte) error {
	panic("streamdeck: not implemented yet (unit U1)")
}

// SetStripJPEG shows a JPEG in a region of the LCD strip.
func (d *Deck) SetStripJPEG(r image.Rectangle, jpeg []byte) error {
	panic("streamdeck: not implemented yet (unit U1)")
}

// FillKey fills a key with one colour.
func (d *Deck) FillKey(key int, c color.RGBA) error {
	panic("streamdeck: not implemented yet (unit U1)")
}

// FillStrip fills the LCD strip with one colour.
func (d *Deck) FillStrip(c color.RGBA) error { panic("streamdeck: not implemented yet (unit U1)") }

// SetBrightness sets the brightness, 0..100.
func (d *Deck) SetBrightness(percent int) error {
	panic("streamdeck: not implemented yet (unit U1)")
}

// Firmware gives the firmware version.
func (d *Deck) Firmware() (string, error) { panic("streamdeck: not implemented yet (unit U1)") }
