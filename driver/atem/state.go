package atem

import (
	"encoding/binary"
	"fmt"
)

// MaxMixEffects is the number of mix effects that State holds. The
// largest ATEM has 4.
const MaxMixEffects = 4

// State is the part of the switcher's state that the client knows. It is
// plain data: a copy is a snapshot, and two states compare with ==.
type State struct {
	// ProtocolVersion is the data of _ver: major << 16 | minor.
	ProtocolVersion uint32
	// MixEffects is the number of mix effects, from _top.
	MixEffects uint8
	// FadeToBlack is the fade to black of each mix effect.
	FadeToBlack [MaxMixEffects]FadeToBlack
}

// FadeToBlack is the fade to black of one mix effect.
type FadeToBlack struct {
	// Known is true after an FtbS or an FtbP for this mix effect.
	Known bool
	FadeState
	// Rate is the length of the fade in frames, from FtbP.
	Rate uint8
}

// apply changes the state for one command from the switcher. This is the
// command registry: a command with another name does not change the
// state. A command for a mix effect that the switcher does not have (see
// _top) is ignored, as in atem-connection. The error tells that the data
// is too short.
func (s *State) apply(c Command) error {
	switch c.Name {
	case "_ver":
		if len(c.Data) < 4 {
			return short(c, 4)
		}
		// A version starts a new session: a new state.
		*s = State{ProtocolVersion: binary.BigEndian.Uint32(c.Data)}
	case "_top":
		if len(c.Data) < 1 {
			return short(c, 1)
		}
		s.MixEffects = c.Data[0]
	case "FtbS":
		me, fs, err := parseFadeState(c.Data)
		if err != nil {
			return err
		}
		if f := s.mixEffect(me); f != nil {
			f.Known = true
			f.FadeState = fs
		}
	case "FtbP":
		me, rate, err := parseFadeRate(c.Data)
		if err != nil {
			return err
		}
		if f := s.mixEffect(me); f != nil {
			f.Known = true
			f.Rate = rate
		}
	}
	return nil
}

// mixEffect gives the fade to black of a mix effect, or nil if the
// switcher does not have it.
func (s *State) mixEffect(me uint8) *FadeToBlack {
	if me >= s.MixEffects || int(me) >= MaxMixEffects {
		return nil
	}
	return &s.FadeToBlack[me]
}

func short(c Command, need int) error {
	return fmt.Errorf("atem: command %s has %d bytes of data, needs %d", c.Name, len(c.Data), need)
}
