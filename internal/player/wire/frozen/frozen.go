// Package frozen gives the messages that bring a new program to a player.
// Every tally must understand every program after this one, also with
// another wire.Version, or a remote needs SSH again. So nothing here ever
// changes: not the types, the sizes, the meanings or the form of the file.
// The handshake and the seal of package secure belong to this too.
//
// The player does the work. It tells what it runs, tally answers with what
// it has, and the player asks for each piece. So tally keeps no state, and
// the player goes on after a loss, and is quiet while a person uses it.
//
// Numbers are little endian. The file on the way is the SHA-256 of the
// program (32 bytes), then the program as raw DEFLATE (RFC 1951).
//
// testdata/messages.txt has an example of each message. The tests of the
// player (remote/src/update.zig) read the same file.
package frozen

import (
	"encoding/binary"
	"errors"
)

// The types. 0x40 to 0x4f and 0xc0 to 0xcf belong to this package: package
// wire never uses them.
const (
	typeHave  = 0x41
	typeNeed  = 0x42
	typeOffer = 0xc1
	typeChunk = 0xc2
)

const (
	// ChunkSize is the bytes in each Chunk but the last one.
	ChunkSize = 12
	// MaxFile is the most bytes of a file.
	MaxFile = 1 << 16 * ChunkSize
	// Burst is the most chunks for one Need.
	Burst = 16
)

// Sum is the start of the SHA-256 of a program. It names the program. It
// is no protection: the seal and the whole SHA-256 are.
type Sum [6]byte

// State is what a player can do with a new program. A receiver takes a
// number that it does not know as one that waits.
type State byte

const (
	ByHand State = iota // it takes none: nothing on the player can go back to the old one
	Ready               // it takes one
	Power               // it takes one later: the battery is low
	Waits               // it has all of it, and starts it when nobody uses the player
	Failed              // it had all of it, but could not write it
	Kept                // a person loaded the program that runs: it stays until tally has another one
)

// Message is one of the messages of this package.
type Message interface{ Encode() []byte }

// Have is what a player tells when it does not know what tally has, and
// when its state changes. tally answers each one with an Offer.
type Have struct {
	State State
	// Runs is the program that runs, and Refused one that did not work
	// here, or zeros.
	Runs, Refused Sum
}

// Offer is the program that tally has for the player. File 0 is none.
type Offer struct {
	Size, File uint32 // bytes of the program, and of the file on the way
	Program    Sum
}

// Need asks for Count chunks of the file, from First on.
type Need struct {
	First uint16
	Count byte
}

// Chunk is a piece of the file.
type Chunk struct {
	Index uint16
	Bytes []byte // ChunkSize, and 1 to ChunkSize in the last one
}

var le = binary.LittleEndian

// Encode gives the frame.
func (m Have) Encode() []byte {
	return append(append([]byte{typeHave, byte(m.State)}, m.Runs[:]...), m.Refused[:]...)
}

// Encode gives the frame.
func (m Offer) Encode() []byte {
	return append(le.AppendUint32(le.AppendUint32([]byte{typeOffer}, m.Size), m.File), m.Program[:]...)
}

// Encode gives the frame.
func (m Need) Encode() []byte { return append(le.AppendUint16([]byte{typeNeed}, m.First), m.Count) }

// Encode gives the frame.
func (m Chunk) Encode() []byte {
	return append(le.AppendUint16([]byte{typeChunk}, m.Index), m.Bytes...)
}

// Is tells if a frame is for this package, also one of a later message.
func Is(frame []byte) bool { return len(frame) > 0 && frame[0]&0x70 == 0x40 }

// ErrFrame is a frame with a wrong size or an unknown type.
var ErrFrame = errors.New("frozen: wrong frame")

// Decode reads a frame. The bytes of a Chunk stay in the frame.
func Decode(b []byte) (Message, error) {
	switch n := len(b); {
	case n == 14 && b[0] == typeHave:
		return Have{State(b[1]), Sum(b[2:8]), Sum(b[8:])}, nil
	case n == 15 && b[0] == typeOffer:
		return Offer{le.Uint32(b[1:]), le.Uint32(b[5:]), Sum(b[9:])}, nil
	case n == 4 && b[0] == typeNeed:
		return Need{le.Uint16(b[1:]), b[3]}, nil
	case n > 3 && n <= 3+ChunkSize && b[0] == typeChunk:
		return Chunk{le.Uint16(b[1:]), b[3:]}, nil
	}
	return nil, ErrFrame
}
