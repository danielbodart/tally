// Package radio carries the frames of a player (internal/player/wire) over
// the dongle of driver/harmonyrf, in place of the USB cable. It also has
// `tally radio`, which checks a dongle, pairs a remote and measures.
//
// docs/harmony-remote.md ("The radio") tells what the radio can do. The
// remote side is remote/src/radio.zig: both read testdata/radio.txt.
package radio

import (
	"errors"

	"github.com/danielbodart/tally/driver/harmonyrf"
)

// MaxFrame is the most bytes of a frame of the player in one radio frame.
const MaxFrame = harmonyrf.FrameSize - 1

// A radio frame always has 28 bytes. The first one is the header of
// Logitech: 5 for a normal message, and a number of 4 bits. Here the number
// tells what the frame is. Nothing in the sources tells that a radio reads
// it; if one does, change only pack and unpack.
//
// The second byte is the type of the message for Logitech and Harmony-NG,
// 0x0a to 0x4e. Here it is the first byte of the frame, and this package
// does not read it.
const (
	header     = 0x50
	headerPart = 0x08 // the frame is not full: the last byte is its length
	headerTool = 0x01 // the frame is of `tally radio`, not of the session
)

// ErrTooLong is a frame that does not fit.
var ErrTooLong = errors.New("radio: the frame is too long")

func pack(frame []byte, tool bool) (out [harmonyrf.FrameSize]byte, err error) {
	if len(frame) > MaxFrame {
		return out, ErrTooLong
	}
	out[0] = header
	copy(out[1:], frame)
	if len(frame) < MaxFrame {
		out[0] |= headerPart
		out[MaxFrame] = byte(len(frame))
	}
	if tool {
		out[0] |= headerTool
	}
	return out, nil
}

// unpack gives the frame, or nil for a frame of another program. A frame
// with no bytes only asks for the next one.
func unpack(in [harmonyrf.FrameSize]byte) (frame []byte, tool bool) {
	tool = in[0]&headerTool != 0
	switch in[0] &^ headerTool {
	case header:
		return in[1:], tool
	case header | headerPart:
		if n := int(in[MaxFrame]); n < MaxFrame {
			return in[1 : 1+n], tool
		}
	}
	return nil, false
}
