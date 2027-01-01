package wire

import (
	"errors"
	"hash/fnv"
)

// ID names a block: the 32-bit FNV-1a hash of its bytes, or 1 where that
// is 0. The ID 0 is no block.
type ID uint32

// IDOf gives the id of a block.
func IDOf(block []byte) ID {
	h := fnv.New32a()
	_, _ = h.Write(block)
	return ID(max(h.Sum32(), 1))
}

// MaxBlock is the most bytes in a block.
const MaxBlock = 256 * PartSize

// Book is all that a player can show without a new message: pages side by
// side, which a swipe turns and which go round, and the table of the hard
// keys. A player shows a book only when it has every block of it, except
// Keys, and keeps the last book until then.
//
// The bytes: Version, Turn, Open, the count of pages, Keys, Flags, then the
// pages.
type Book struct {
	// Turn makes the player go to the page Open when it changes. Else the
	// player stays on the page with the same Name, and keeps its scroll.
	Turn  byte
	Open  byte // the index of a page
	Keys  ID
	Flags BookFlags
	Pages []ID // 1 to 8
}

// BookFlags is what a book asks of the player.
type BookFlags byte

// Stay keeps a display that is on from going off, while a press that began
// on this player runs. The normal time to dark starts when a book without it
// shows. It does nothing while the player has no answer from tally, nor 10
// minutes after the last key or touch: a fault in tally cannot drain the
// battery.
const Stay BookFlags = 1

// Running tells that an app shows, such as the trackpad. No update of the
// program starts then. tally closes the app after Silence.
const Running BookFlags = 2

// Page is one screen, or more than one with a scroll.
//
// The bytes: Name, Hold, HoldFrom, BlinkOn, BlinkOff, Lap, Bar, the count of
// items, Height, Top, Title, then the items.
type Page struct {
	// Name is the same number for the same page when its content changes.
	Name byte
	// Hold is how long a finger holds an item for a Hold event, and HoldFrom
	// when the ring of the hold starts. BlinkOn and BlinkOff are the times of
	// a blink, and Lap is one lap of a ring. The unit is 20 ms.
	Hold, HoldFrom, BlinkOn, BlinkOff, Lap byte
	// Bar is the height of the title at the bottom of the screen. It does
	// not scroll. With two pages or more, the player draws a dot for each at
	// its right end.
	Bar byte
	// Height is the height of the items. More than the screen without the bar scrolls.
	Height uint16
	// Top is where the page scrolls to, while the person did not scroll it.
	Top   uint16
	Title ID // a Face, or 0
	Items []Item
}

// Motion is what an item does by itself, and how it takes a finger. All
// motion stops while the player has no answer from tally.
type Motion uint16

const (
	// Blink shows Face for BlinkOn, then Alt for BlinkOff.
	Blink Motion = 1 << iota
	// Lap uncovers the edge of Alt over Track, clockwise from the top centre,
	// in the time Lap, again and again.
	Lap
	// Holdable gives a Hold event after the time Hold, and uncovers the edge
	// of Alt over Track from the time HoldFrom until then. A shorter touch
	// gives a Tap.
	Holdable
	// Pad is a trackpad: it gives Pointer messages and no Event, and it
	// takes the swipe and the scroll.
	Pad
	// Held makes the page a gamepad. The Tilt messages tell where the finger
	// is, and there is no Event. The page has no swipe and no scroll. The Sticks
	// messages tell which item shows its Alt.
	Held
	// InView makes the page scroll to this item, if the item does not show in
	// full, while the page is not on the screen.
	InView
	// LevelX moves the item across with X of Sticks, LevelY moves it up and
	// down with Y, and Thumb moves it with the stick under the thumb: by at most
	// Ring px from its place. It is in front of the items before it, and its
	// black is not drawn.
	LevelX
	LevelY
	Thumb
)

// Item is a face at a place on a page.
//
// The bytes: Face, Alt, Track, X, Y, Touch, Motion, Ring.
type Item struct {
	Face, Alt ID // Alt is 0 with no motion that needs it
	Track     ID // Face with the faint ring under a ring that grows, or 0
	X, Y      uint16
	Touch     byte // what an Event gives back; 0 takes no finger
	Motion    Motion
	// Ring is the number of a ring that laps. It starts at the top in the
	// first book that has it, and goes on in the next ones. Items with the
	// same number go round together. LevelX, LevelY and Thumb use it for
	// something else. For a Pad it is the width, in px, of the strip at its
	// right and lower edge that scrolls.
	Ring byte
}

// Face is a picture made of shapes, from back to front, on black.
//
// The bytes: Width, Height, the count of shapes, then the shapes.
type Face struct {
	Width, Height uint16 // at most 240 x 320
	Shapes        []Placed
}

// Placed is a Shape at a place on a face, in one colour. A shape is a
// block with the bytes of raster.Shape.
//
// The bytes: Shape, X, Y, Color, Alpha.
type Placed struct {
	Shape ID
	X, Y  int16  // 1/8 pixel
	Color uint16 // RGB565
	Alpha byte
}

// Keys is what the hard keys do. A key with no entry does nothing.
//
// The bytes: the count, then the entries.
type Keys []Key

// KeyFlags say which events of a key go to tally.
type KeyFlags byte

const (
	// KeyShort: a press. With KeyLong too, it is a KeyPress that comes when
	// the key goes up before the time Hold.
	KeyShort KeyFlags = 1 << iota
	// KeyLong: a KeyHold after the time Hold.
	KeyLong
	// KeyRepeats: KeyRepeat while the key is down, and KeyRelease at the end.
	KeyRepeats
	// KeyHeld: on the page of a gamepad, the Tilt messages tell if the key is
	// down, and there is no Event. At most 16 keys have it.
	KeyHeld
)

// Key is one hard key.
//
// The bytes: Code, Flags, Hold, Protocol, Frames, Signal.
type Key struct {
	Code  uint16 // the Linux key code
	Flags KeyFlags
	Hold  byte // in 20 ms
	// Protocol, Frames and Signal are the infrared code that the player
	// sends by itself for a short press when tally does not answer. A key
	// never does both.
	Protocol Protocol
	Frames   byte
	Signal   uint32
}

// Protocol is a form of infrared code.
type Protocol byte

const (
	NoIR   Protocol = iota
	IRSky           // RC6 mode 6 with 28 bits
	IRSony          // SIRC with 12 bits, device 1: a 7-bit command
)

const (
	bookHead, pageHead, faceHead, keysHead = 9, 16, 5, 1
	itemSize, placedSize, keySize          = 20, 11, 10
	pageSize                               = 4
)

func (v Book) Bytes() []byte {
	b := []byte{Version, v.Turn, v.Open, byte(len(v.Pages))}
	b = append(le.AppendUint32(b, uint32(v.Keys)), byte(v.Flags))
	for _, p := range v.Pages {
		b = le.AppendUint32(b, uint32(p))
	}
	return b
}

func (v Page) Bytes() []byte {
	b := []byte{v.Name, v.Hold, v.HoldFrom, v.BlinkOn, v.BlinkOff, v.Lap, v.Bar, byte(len(v.Items))}
	b = le.AppendUint32(le.AppendUint16(le.AppendUint16(b, v.Height), v.Top), uint32(v.Title))
	for _, i := range v.Items {
		b = le.AppendUint32(le.AppendUint32(le.AppendUint32(b, uint32(i.Face)), uint32(i.Alt)), uint32(i.Track))
		b = append(le.AppendUint16(le.AppendUint16(b, i.X), i.Y), i.Touch, byte(i.Motion), byte(i.Motion>>8), i.Ring)
	}
	return b
}

func (v Face) Bytes() []byte {
	b := append(le.AppendUint16(le.AppendUint16(nil, v.Width), v.Height), byte(len(v.Shapes)))
	for _, s := range v.Shapes {
		b = le.AppendUint32(b, uint32(s.Shape))
		b = le.AppendUint16(le.AppendUint16(b, uint16(s.X)), uint16(s.Y))
		b = append(le.AppendUint16(b, s.Color), s.Alpha)
	}
	return b
}

func (v Keys) Bytes() []byte {
	b := []byte{byte(len(v))}
	for _, k := range v {
		b = append(le.AppendUint16(b, k.Code), byte(k.Flags), k.Hold, byte(k.Protocol), k.Frames)
		b = le.AppendUint32(b, k.Signal)
	}
	return b
}

// ErrBlock is a block with a wrong size.
var ErrBlock = errors.New("wire: wrong block")

// list gives the entries after a head, if the size is right.
func list(b []byte, head, count, size int) ([]byte, error) {
	if len(b) != head+count*size {
		return nil, ErrBlock
	}
	return b[head:], nil
}

func ParseBook(b []byte) (Book, error) {
	if len(b) < bookHead || b[0] != Version {
		return Book{}, ErrBlock
	}
	n := int(b[3])
	rest, err := list(b, bookHead, n, pageSize)
	if err != nil || n < 1 || n > 8 || int(b[2]) >= n {
		return Book{}, ErrBlock
	}
	v := Book{Turn: b[1], Open: b[2], Keys: ID(le.Uint32(b[4:])), Flags: BookFlags(b[8])}
	for ; len(rest) > 0; rest = rest[pageSize:] {
		v.Pages = append(v.Pages, ID(le.Uint32(rest)))
	}
	return v, nil
}

func ParsePage(b []byte) (Page, error) {
	if len(b) < pageHead {
		return Page{}, ErrBlock
	}
	rest, err := list(b, pageHead, int(b[7]), itemSize)
	if err != nil {
		return Page{}, err
	}
	v := Page{Name: b[0], Hold: b[1], HoldFrom: b[2], BlinkOn: b[3], BlinkOff: b[4], Lap: b[5], Bar: b[6], Height: le.Uint16(b[8:]), Top: le.Uint16(b[10:]), Title: ID(le.Uint32(b[12:]))}
	for ; len(rest) > 0; rest = rest[itemSize:] {
		v.Items = append(v.Items, Item{
			Face: ID(le.Uint32(rest)), Alt: ID(le.Uint32(rest[4:])), Track: ID(le.Uint32(rest[8:])),
			X: le.Uint16(rest[12:]), Y: le.Uint16(rest[14:]), Touch: rest[16], Motion: Motion(le.Uint16(rest[17:])), Ring: rest[19],
		})
	}
	return v, nil
}

func ParseFace(b []byte) (Face, error) {
	if len(b) < faceHead {
		return Face{}, ErrBlock
	}
	v := Face{Width: le.Uint16(b), Height: le.Uint16(b[2:])}
	rest, err := list(b, faceHead, int(b[4]), placedSize)
	if err != nil || v.Width == 0 || v.Width > 240 || v.Height == 0 || v.Height > 320 {
		return Face{}, ErrBlock
	}
	for ; len(rest) > 0; rest = rest[placedSize:] {
		v.Shapes = append(v.Shapes, Placed{
			Shape: ID(le.Uint32(rest)), X: int16(le.Uint16(rest[4:])), Y: int16(le.Uint16(rest[6:])),
			Color: le.Uint16(rest[8:]), Alpha: rest[10],
		})
	}
	return v, nil
}

func ParseKeys(b []byte) (Keys, error) {
	if len(b) < keysHead {
		return nil, ErrBlock
	}
	rest, err := list(b, keysHead, int(b[0]), keySize)
	if err != nil {
		return nil, err
	}
	var v Keys
	for ; len(rest) > 0; rest = rest[keySize:] {
		v = append(v, Key{
			Code: le.Uint16(rest), Flags: KeyFlags(rest[2]), Hold: rest[3],
			Protocol: Protocol(rest[4]), Frames: rest[5], Signal: le.Uint32(rest[6:]),
		})
	}
	return v, nil
}
