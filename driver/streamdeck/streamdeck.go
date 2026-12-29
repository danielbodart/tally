// Package streamdeck drives an Elgato Stream Deck + over HID, with the Go
// standard library only. It is written so that it can become a library
// of its own: no package state, no init work, a small API.
//
// It takes JPEG bytes for keys and LCD regions; it has no image scaling,
// no fonts and no timing logic. Events come in one ordered channel that
// never drops an event.
//
// The wire format is the one of the Elgato HID reference
// (docs.elgato.com/streamdeck/hid) and of @elgato-stream-deck/core 7.9.0,
// which the TS tally uses.
package streamdeck

import (
	"errors"
	"fmt"
	"image"
	"time"
)

// VendorElgato is the USB vendor ID of Elgato.
const VendorElgato = 0x0fd9

// Model is a deck model. Only the Stream Deck + is supported. List also
// gives other Elgato decks, with ID and Name only, so that a caller can
// tell what it found.
type Model struct {
	// ID is the model ID of @elgato-stream-deck/core, as "plus".
	ID        string
	Name      string
	VendorID  uint16
	ProductID uint16
	// Keys in rows of Columns, each KeySize x KeySize px.
	Keys, Columns, KeySize int
	Dials                  int
	// Strip is the LCD strip size, 0 x 0 if none.
	Strip image.Point
}

// productPlus is the USB product ID of the Stream Deck +.
const productPlus = 0x0084

// Plus gives the Stream Deck + (USB 0fd9:0084).
func Plus() Model {
	return Model{
		ID: "plus", Name: "Stream Deck +", VendorID: VendorElgato, ProductID: productPlus,
		Keys: 8, Columns: 4, KeySize: 120, Dials: 4, Strip: image.Pt(800, 100),
	}
}

// Supported tells if this package can drive the model: its USB vendor
// and product ID are those of the Stream Deck +.
func (m Model) Supported() bool { return m.VendorID == VendorElgato && m.ProductID == productPlus }

// ModelByUSB gives the model of a USB vendor and product ID. The table is
// the one of @elgato-stream-deck/core 7.9.0, without the Corsair Galleon.
func ModelByUSB(vendor, product uint16) (Model, bool) {
	if vendor != VendorElgato {
		return Model{}, false
	}
	if product == productPlus {
		return Plus(), true
	}
	var id, name string
	switch product {
	case 0x0060:
		id, name = "original", "Stream Deck"
	case 0x0063, 0x0090, 0x00b3:
		id, name = "mini", "Stream Deck Mini"
	case 0x006c, 0x008f:
		id, name = "xl", "Stream Deck XL"
	case 0x006d:
		id, name = "originalv2", "Stream Deck"
	case 0x0080:
		id, name = "original-mk2", "Stream Deck MK.2"
	case 0x00a5:
		id, name = "original-mk2-scissor", "Stream Deck MK.2 (Scissor)"
	case 0x0086:
		id, name = "pedal", "Stream Deck Pedal"
	case 0x009a:
		id, name = "neo", "Stream Deck Neo"
	case 0x00aa:
		id, name = "studio", "Stream Deck Studio"
	case 0x00b8:
		id, name = "6-module", "Stream Deck 6 Module"
	case 0x00b9:
		id, name = "15-module", "Stream Deck 15 Module"
	case 0x00e4:
		id, name = "15-module-scissor", "Stream Deck 15 Module (Scissor)"
	case 0x00ba:
		id, name = "32-module", "Stream Deck 32 Module"
	case 0x00c6:
		id, name = "plus-xl", "Stream Deck + XL"
	default:
		return Model{}, false
	}
	return Model{ID: id, Name: name, VendorID: vendor, ProductID: product}, true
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
	// DialTurn: Ticks is signed (positive is clockwise), and one event
	// can carry more than one tick.
	DialTurn
	// Tap is a short touch of the strip at Pos.
	Tap
	// LongTap is a long touch of the strip at Pos. The deck decides what
	// is long.
	LongTap
	// Swipe goes from Pos to End.
	Swipe
)

func (k EventKind) String() string {
	switch k {
	case KeyDown:
		return "KeyDown"
	case KeyUp:
		return "KeyUp"
	case DialDown:
		return "DialDown"
	case DialUp:
		return "DialUp"
	case DialTurn:
		return "DialTurn"
	case Tap:
		return "Tap"
	case LongTap:
		return "LongTap"
	case Swipe:
		return "Swipe"
	}
	return fmt.Sprintf("EventKind(%d)", int(k))
}

// Event is one input event. Index is the key or the dial. Points are in
// the strip's pixels.
//
// The deck tells a touch of the strip only after the finger goes up: as
// a tap, a long tap or a swipe. There is no touch down.
type Event struct {
	Kind     EventKind
	Index    int
	Ticks    int
	Pos, End image.Point
	// At is the time of the HID read.
	At time.Time
}

// Transport moves HID reports. Each report starts with its report ID.
// The Linux transport uses /dev/hidraw.
type Transport interface {
	// Read blocks for the next input report. Close must make a blocked
	// Read return.
	Read() ([]byte, error)
	// Write sends one output report.
	Write(report []byte) error
	// GetFeature gets feature report id.
	GetFeature(id byte) ([]byte, error)
	// SetFeature sends a feature report.
	SetFeature(report []byte) error
	Close() error
}

var (
	// ErrClosed is the error of a call on a closed deck.
	ErrClosed = errors.New("streamdeck: the deck is closed")
	// ErrBusy tells that another program holds the deck.
	ErrBusy = errors.New("streamdeck: another program holds the deck")
	// ErrNotSupported tells that this system has no transport yet.
	ErrNotSupported = errors.New("streamdeck: not supported on this system")
)
