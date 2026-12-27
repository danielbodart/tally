package atem

import (
	"encoding/binary"
	"fmt"
)

// The packet header has 12 bytes, big-endian:
//
//	0-1   flags (top 5 bits) and length (low 11 bits)
//	2-3   session id
//	4-5   ack id, in an ack reply
//	6-7   the first id to send again, in a retransmit request
//	10-11 packet id
const headerSize = 12

// Packet flags.
const (
	flagAckRequest        = 0x01
	flagNewSessionID      = 0x02
	flagIsRetransmit      = 0x04
	flagRetransmitRequest = 0x08
	flagAckReply          = 0x10
)

// maxPacketID is the first id that is not used: ids have 15 bits.
const maxPacketID = 1 << 15

// maxLength is the largest length that the 11 bits of the header hold.
const maxLength = 0x07ff

// maxPacketSize is the size of the packets that the client sends, as
// the ATEM software does (atem-connection DEFAULT_MAX_PACKET_SIZE).
const maxPacketSize = 1416

// hello opens a session. Its flags are NewSessionID and its session id
// is 0x53ab, as in atem-connection.
const hello = "\x10\x14\x53\xab\x00\x00\x00\x00\x00\x3a\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00"

type header struct {
	flags          uint8
	length         uint16
	session        uint16
	ackID          uint16
	retransmitFrom uint16
	packetID       uint16
}

// parseHeader reads a header. It is false when b is too short.
func parseHeader(b []byte) (header, bool) {
	if len(b) < headerSize {
		return header{}, false
	}
	word := binary.BigEndian.Uint16(b[0:])
	return header{
		flags:          uint8(word >> 11),
		length:         word & maxLength,
		session:        binary.BigEndian.Uint16(b[2:]),
		ackID:          binary.BigEndian.Uint16(b[4:]),
		retransmitFrom: binary.BigEndian.Uint16(b[6:]),
		packetID:       binary.BigEndian.Uint16(b[10:]),
	}, true
}

// packet gives a header and its payload as one packet. The length comes
// from the payload.
func (h header) packet(payload []byte) []byte {
	b := make([]byte, headerSize+len(payload))
	binary.BigEndian.PutUint16(b[0:], uint16(h.flags)<<11|uint16(len(b))&maxLength)
	binary.BigEndian.PutUint16(b[2:], h.session)
	binary.BigEndian.PutUint16(b[4:], h.ackID)
	binary.BigEndian.PutUint16(b[6:], h.retransmitFrom)
	binary.BigEndian.PutUint16(b[10:], h.packetID)
	copy(b[headerSize:], payload)
	return b
}

// covered tells if an ack of ackID covers the packet id: the id is equal,
// or less than half of the id space before it, with the wrap at 32768.
// It is _isPacketCoveredByAck of atem-connection.
func covered(ackID, id uint16) bool {
	const tolerance = maxPacketID / 2
	a, p := int(ackID), int(id)
	shortlyBefore := p < a && p+tolerance > a
	shortlyAfter := p > a && p < a+tolerance
	beforeWrap := p > a+tolerance
	return p == a || ((shortlyBefore || beforeWrap) && !shortlyAfter)
}

// A command in a payload has an 8-byte header: a 2-byte length (with the
// header), 2 bytes zero, the 4-letter name. The data follows.
const commandHeaderSize = 8

// splitCommands reads the commands of a payload. A length under 8 ends
// the payload, as atem-connection does. A length past the end is an
// error; the commands before it are still given.
func splitCommands(payload []byte) ([]Command, error) {
	var cmds []Command
	for len(payload) > commandHeaderSize {
		n := int(binary.BigEndian.Uint16(payload[0:]))
		name := string(payload[4:8])
		if n < commandHeaderSize {
			break
		}
		if n > len(payload) {
			return cmds, fmt.Errorf("command %s has length %d, but only %d bytes remain", name, n, len(payload))
		}
		cmds = append(cmds, Command{Name: name, Data: payload[commandHeaderSize:n:n]})
		payload = payload[n:]
	}
	return cmds, nil
}

// appendCommand adds a command, with its header, to b.
func appendCommand(b []byte, c Command) []byte {
	var h [commandHeaderSize]byte
	binary.BigEndian.PutUint16(h[0:], uint16(commandHeaderSize+len(c.Data)))
	copy(h[4:], c.Name)
	b = append(b, h[:]...)
	return append(b, c.Data...)
}

// buildPayloads puts commands into payloads of at most max bytes, in
// order, as the PacketBuilder of atem-connection does. A command that is
// larger than max goes alone in a payload. A name must have 4 bytes, and
// a command must fit in one packet.
func buildPayloads(cmds []Command, max int) ([][]byte, error) {
	var out [][]byte
	var cur []byte
	for _, c := range cmds {
		if len(c.Name) != 4 {
			return nil, fmt.Errorf("atem: command name %q does not have 4 bytes", c.Name)
		}
		size := commandHeaderSize + len(c.Data)
		if size > maxLength-headerSize {
			return nil, fmt.Errorf("atem: command %s is too large to send (%d bytes, maximum is %d bytes)", c.Name, size, maxLength-headerSize)
		}
		if len(cur) > 0 && len(cur)+size > max {
			out = append(out, cur)
			cur = nil
		}
		cur = appendCommand(cur, c)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out, nil
}
