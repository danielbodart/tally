package streamdeck

import (
	"encoding/binary"
	"image"
	"time"
)

// Parser turns input reports into events. It keeps the state of each key
// and dial, because the deck sends the state of all of them and an event
// is a change. Use one Parser for one deck, from one goroutine.
//
// The layout of an input report (byte 0 is the report ID 0x01):
//
//	keys:     01 00 <len16> <state of key 0..7>
//	touch:    01 02 <len16> <type> <reserved> <x16> <y16> [<end x16> <end y16>]
//	          type 1 tap, 2 long tap, 3 swipe
//	encoders: 01 03 <len16> 00 <state of dial 0..3>
//	          01 03 <len16> 01 <int8 ticks of dial 0..3>
//
// Numbers are little endian.
type Parser struct {
	model Model
	keys  []bool
	dials []bool
}

// NewParser makes a parser for a model. All keys and dials start up.
func NewParser(m Model) *Parser {
	return &Parser{model: m, keys: make([]bool, m.Keys), dials: make([]bool, m.Dials)}
}

// Parse appends the events of one report to out, in the order of the
// keys and dials, and gives the new slice. at is the time of the read. A
// report that is unknown or too short gives no event.
func (p *Parser) Parse(report []byte, at time.Time, out []Event) []Event {
	if len(report) < 2 || report[0] != reportInput {
		return out
	}
	switch report[1] {
	case inputKeys:
		return edges(report, 4, p.keys, KeyDown, KeyUp, at, out)
	case inputEncoder:
		if len(report) < 5 {
			return out
		}
		switch report[4] {
		case 0x00:
			return edges(report, 5, p.dials, DialDown, DialUp, at, out)
		case 0x01:
			if len(report) < 5+len(p.dials) {
				return out
			}
			for i := range p.dials {
				if t := int8(report[5+i]); t != 0 {
					out = append(out, Event{Kind: DialTurn, Index: i, Ticks: int(t), At: at})
				}
			}
		}
	case inputTouch:
		if len(report) < 10 {
			return out
		}
		pos := point(report[6:])
		switch report[4] {
		case 1:
			out = append(out, Event{Kind: Tap, Pos: pos, At: at})
		case 2:
			out = append(out, Event{Kind: LongTap, Pos: pos, At: at})
		case 3:
			if len(report) < 14 {
				return out
			}
			out = append(out, Event{Kind: Swipe, Pos: pos, End: point(report[10:]), At: at})
		}
	}
	return out
}

// edges compares the states from report[from] with the kept states, and
// gives an event for each change.
func edges(report []byte, from int, state []bool, down, up EventKind, at time.Time, out []Event) []Event {
	if len(report) < from+len(state) {
		return out
	}
	for i := range state {
		now := report[from+i] != 0
		if now == state[i] {
			continue
		}
		state[i] = now
		kind := up
		if now {
			kind = down
		}
		out = append(out, Event{Kind: kind, Index: i, At: at})
	}
	return out
}

func point(b []byte) image.Point {
	return image.Pt(int(binary.LittleEndian.Uint16(b)), int(binary.LittleEndian.Uint16(b[2:])))
}
