// Package wire gives the messages between tally and a player: a remote
// with its own screen that shows what tally sends. It has no I/O.
//
// A frame is a type, the session of the sender, and the data. A Part has
// no session. Package secure seals each frame in the 25 bytes that one
// frame of the radio carries, and the cable keeps the same limit. A frame
// can get lost, come twice, or come late. Numbers are little endian.
//
// Everything that the screen shows is a block (block.go): bytes with an
// id that comes from the bytes. tally says which Book is the newest with
// a Root. The player asks for each block that it does not have with a
// Want, and gets Parts. So a loss, a restart and a new design need no
// other message.
//
// testdata/messages.txt has an example of each message and block. The
// tests of the player (remote/src/wire.zig) read the same file.
package wire

import (
	"encoding/binary"
	"errors"
)

// Version is the version of the format. Another version in a Hello means
// that the program on the player must change.
const Version = 6

const (
	// MaxFrame is the most bytes in a frame: those of a full Part.
	MaxFrame = 4 + PartSize
	// PartSize is the bytes of a block in each Part but the last one.
	PartSize = 12
	// Window is the most parts that a player asks for and does not have yet.
	Window = 16
)

// Type is the type of a message. A type with the high bit goes to the player.
type Type byte

const (
	TypeHello   Type = 0x01
	TypeWant    Type = 0x02
	TypeEvent   Type = 0x03
	TypePointer Type = 0x04
	TypeTilt    Type = 0x05

	TypeRoot     Type = 0x81
	TypePart     Type = 0x82
	TypeAck      Type = 0x83
	TypeFeedback Type = 0x84
	TypeSticks   Type = 0x85
)

// Message is one of the messages of this package.
type Message interface {
	kind() Type
	data(b []byte) []byte
}

// Caps are the abilities of a player.
type Caps byte

const (
	CapTouch    Caps = 1 << iota // a touchscreen that reports a finger while it moves
	CapHardKeys                  // keys beside the screen
	CapIR                        // an infrared transmitter
	CapVibrate
	CapTilt // a sensor that tells how the player is held
)

// Hello is what a player sends when its session starts, each second while
// its display is on, and when a value changes. tally answers with a Root.
type Hello struct {
	Version byte
	Caps    Caps
	Width   uint16
	Height  uint16
	Battery byte // percent, or 255 if it is not known
	OnPower bool
	Shown   byte   // the Gen of the Root that shows, 0 for none
	First   byte   // the Seq of the oldest event that tally did not acknowledge, or of the next one
	Millis  uint16 // the time on the player
}

// Want asks for Count parts of a block, from the part First on. The parts
// come back with Ref, a number that the player gives to each load.
type Want struct {
	Ref   byte
	ID    ID
	First byte
	Count byte
}

// Kind is what an Event tells.
type Kind byte

const (
	// KeyPress, KeyHold, KeyRepeat and KeyRelease are for a hard key: Code
	// is its Linux key code. The key table (Keys) says which ones come.
	KeyPress Kind = iota + 1
	KeyHold
	KeyRepeat
	KeyRelease
	// Tap and Hold are for an item of a page.
	Tap
	Hold
	// Found tells that a person ended BuzzFind.
	Found
)

// Event is a key or a touch. The player sends it again until tally
// acknowledges it, and tally takes each Seq once and in order.
type Event struct {
	Seq   byte // 1 to 255, then 1 again
	Age   byte // how long ago it was, in 10 ms, at most 255
	Kind  Kind
	Code  uint16
	Page  ID // the page of the touch, or the one that showed when a key acted
	Touch byte
	// Millis is the time on the player when it sends the event. So tally
	// knows an event that was long on its way.
	Millis uint16
}

// Pointer is the state of a page's Pad. All values but Buttons are totals
// that wrap round, so a lost message costs nothing when the next one comes.
type Pointer struct {
	Seq     uint16
	Buttons byte // the hard buttons that are down: bit 0 left, bit 1 right
	Taps    byte
	Holds   byte
	X, Y    uint16 // units of the touch sensor, with the acceleration of the player
	// Wheel goes up, and Pan to the right, in steps of a wheel.
	Wheel, Pan byte
	Millis     uint16 // the time on the player
}

// Tilt is the state of a gamepad: a page with items that have the Motion
// Held. It has no totals: the newest one tells all. A player sends it at
// once for a key or a finger, and each 20 ms at most while the tilt changes.
// The last one goes four times, as a Pointer does. While the page shows, the
// newest Pointer or Tilt also goes each second.
type Tilt struct {
	Seq  byte   // it wraps round: a message on the radio has 15 bytes at most
	Keys uint16 // the KeyHeld keys that are down: bit 0 is the first one in Keys
	// Fingers are the ones on the screen. A finger keeps its place here until
	// it lifts.
	Fingers [2]Finger
	// Right, Up and Out tell how far the right side, the top and the front of
	// the player point up, in 1/250 of the gravity, from -512 to 511. All 0 is
	// not known: the player stopped.
	Right, Up, Out int16
	Millis         uint16 // the time on the player
}

// Finger is a place on the screen: X is the column plus 1, or 0 for no
// finger, and Y is the row divided by 2.
type Finger struct{ X, Y byte }

// Root names the newest Book. tally sends it when the book changes, as an
// answer to a Hello, and each second.
type Root struct {
	Gen  byte // 1 to 255, then 1 again
	Book ID
	Next byte // the Seq of the event that tally expects, as in Ack
}

// Part is some bytes of a block, or none if tally does not know the block.
type Part struct {
	Ref   byte // of the Want
	Index byte
	Last  byte   // the Index of the last part of the block
	Bytes []byte // PartSize, and 1 to PartSize in the last part
}

// Ack tells which event tally expects: it has each one before it.
type Ack struct{ Next byte }

// Buzz is what a Feedback does.
type Buzz byte

const (
	BuzzFail  Buzz = iota + 2 // two long pulses
	BuzzFind                  // lights and pulses until a person has the player, or BuzzStop
	BuzzStop                  // ends BuzzFind
	BuzzOnce                  // a short pulse
	BuzzTwice                 // two short pulses
)

// Feedback makes the player buzz. Seq changes for each one, and the player
// does nothing for the first one of a session, or for the last one again.
type Feedback struct {
	Seq  byte
	Buzz Buzz
}

// Sticks is what a gamepad shows, as an answer to a Tilt: the place of each
// stick, as the computer has it, and the item that shows its Alt. The newest
// one tells all.
type Sticks struct {
	X, Y           int8 // the stick of the tilt, from -127 to 127: right and down are above 0
	ThumbX, ThumbY int8 // the stick under the thumb
	Lit            byte // the Touch of an item, or 0
}

func (Hello) kind() Type    { return TypeHello }
func (Want) kind() Type     { return TypeWant }
func (Event) kind() Type    { return TypeEvent }
func (Pointer) kind() Type  { return TypePointer }
func (Tilt) kind() Type     { return TypeTilt }
func (Root) kind() Type     { return TypeRoot }
func (Part) kind() Type     { return TypePart }
func (Ack) kind() Type      { return TypeAck }
func (Feedback) kind() Type { return TypeFeedback }
func (Sticks) kind() Type   { return TypeSticks }

var le = binary.LittleEndian

func oneIf(v bool) byte {
	if v {
		return 1
	}
	return 0
}

func (m Hello) data(b []byte) []byte {
	b = append(b, m.Version, byte(m.Caps))
	b = le.AppendUint16(le.AppendUint16(b, m.Width), m.Height)
	return le.AppendUint16(append(b, m.Battery, oneIf(m.OnPower), m.Shown, m.First), m.Millis)
}

func (m Want) data(b []byte) []byte {
	return append(le.AppendUint32(append(b, m.Ref), uint32(m.ID)), m.First, m.Count)
}

func (m Event) data(b []byte) []byte {
	b = le.AppendUint16(append(b, m.Seq, m.Age, byte(m.Kind)), m.Code)
	return le.AppendUint16(append(le.AppendUint32(b, uint32(m.Page)), m.Touch), m.Millis)
}

func (m Pointer) data(b []byte) []byte {
	b = append(le.AppendUint16(b, m.Seq), m.Buttons, m.Taps, m.Holds)
	for _, v := range [...]uint16{m.X, m.Y, uint16(m.Pan)<<8 | uint16(m.Wheel), m.Millis} {
		b = le.AppendUint16(b, v)
	}
	return b
}

func (m Tilt) data(b []byte) []byte {
	b = le.AppendUint16(append(b, m.Seq), m.Keys)
	for _, f := range m.Fingers {
		b = append(b, f.X, f.Y)
	}
	var tilt uint32 // 10 bits for each one
	for i, v := range [...]int16{m.Right, m.Up, m.Out} {
		tilt |= uint32(v) & 0x3ff << (10 * i)
	}
	return le.AppendUint16(le.AppendUint32(b, tilt), m.Millis)
}

func (m Root) data(b []byte) []byte {
	return append(le.AppendUint32(append(b, m.Gen), uint32(m.Book)), m.Next)
}

func (m Part) data(b []byte) []byte {
	return append(append(b, m.Ref, m.Index, m.Last), m.Bytes...)
}

func (m Ack) data(b []byte) []byte      { return append(b, m.Next) }
func (m Feedback) data(b []byte) []byte { return append(b, m.Seq, byte(m.Buzz)) }
func (m Sticks) data(b []byte) []byte {
	return append(b, byte(m.X), byte(m.Y), byte(m.ThumbX), byte(m.ThumbY), m.Lit)
}

// Encode gives the frame of a message.
func Encode(session byte, m Message) []byte {
	head := []byte{byte(m.kind()), session}
	if m.kind() == TypePart {
		head = head[:1]
	}
	return m.data(head)
}

// ErrFrame is a frame with a wrong size or an unknown type.
var ErrFrame = errors.New("wire: wrong frame")

// Decode reads a frame. The bytes of a Part stay in the frame, and its
// session is 0.
func Decode(frame []byte) (session byte, m Message, err error) {
	if len(frame) < 2 || len(frame) > MaxFrame {
		return 0, nil, ErrFrame
	}
	if Type(frame[0]) == TypePart {
		if len(frame) < 4 {
			return 0, nil, ErrFrame
		}
		return 0, Part{frame[1], frame[2], frame[3], frame[4:]}, nil
	}
	d := frame[2:]
	size := map[Type]int{TypeHello: 12, TypeWant: 7, TypeEvent: 12, TypePointer: 13, TypeTilt: 13, TypeRoot: 6, TypeAck: 1, TypeFeedback: 2, TypeSticks: 5}
	t := Type(frame[0])
	if n, ok := size[t]; !ok || len(d) != n {
		return 0, nil, ErrFrame
	}
	id := func(at int) ID { return ID(le.Uint32(d[at:])) }
	switch t {
	case TypeHello:
		m = Hello{d[0], Caps(d[1]), le.Uint16(d[2:]), le.Uint16(d[4:]), d[6], d[7] != 0, d[8], d[9], le.Uint16(d[10:])}
	case TypeWant:
		m = Want{d[0], id(1), d[5], d[6]}
	case TypeEvent:
		m = Event{d[0], d[1], Kind(d[2]), le.Uint16(d[3:]), id(5), d[9], le.Uint16(d[10:])}
	case TypePointer:
		m = Pointer{le.Uint16(d), d[2], d[3], d[4], le.Uint16(d[5:]), le.Uint16(d[7:]), d[9], d[10], le.Uint16(d[11:])}
	case TypeTilt:
		tilt := func(i int) int16 { return int16(int32(le.Uint32(d[7:])<<(22-10*i)) >> 22) }
		m = Tilt{d[0], le.Uint16(d[1:]), [2]Finger{{d[3], d[4]}, {d[5], d[6]}}, tilt(0), tilt(1), tilt(2), le.Uint16(d[11:])}
	case TypeRoot:
		m = Root{d[0], id(1), d[5]}
	case TypeAck:
		m = Ack{d[0]}
	case TypeFeedback:
		m = Feedback{d[0], Buzz(d[1])}
	case TypeSticks:
		m = Sticks{int8(d[0]), int8(d[1]), int8(d[2]), int8(d[3]), d[4]}
	}
	return frame[1], m, nil
}
