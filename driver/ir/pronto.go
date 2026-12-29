package ir

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// prontoUnit is the time of one Pronto clock tick, in µs.
const prontoUnit = 0.241246

// Pronto is a learned Pronto code (format 0000): a carrier, a sequence
// that goes once, and a sequence that repeats.
type Pronto struct {
	Carrier int
	// Once and Repeat are frames; their Gap is the last space of the
	// sequence. Either can be empty.
	Once, Repeat Frame
}

// ParsePronto reads Pronto hex: groups of 4 hex digits, such as
// "0000 006D 0022 0002 0157 00AC ...". Only the learned format 0000 is
// known.
func ParsePronto(s string) (Pronto, error) {
	ws := strings.Fields(s)
	if len(ws) < 4 {
		return Pronto{}, errors.New("ir: Pronto hex needs at least 4 words, such as \"0000 006D 0000 0001 ...\"")
	}
	v := make([]uint32, len(ws))
	for i, w := range ws {
		n, err := strconv.ParseUint(w, 16, 16)
		if err != nil || len(w) != 4 {
			return Pronto{}, fmt.Errorf("ir: Pronto word %d (%q) is not 4 hex digits", i+1, w)
		}
		v[i] = uint32(n)
	}
	if v[0] != 0 {
		return Pronto{}, fmt.Errorf("ir: Pronto format %04X is not known; only 0000 (learned) is", v[0])
	}
	if v[1] == 0 {
		return Pronto{}, errors.New("ir: Pronto carrier word is 0")
	}
	once, rep := int(v[2]), int(v[3])
	if once+rep == 0 {
		return Pronto{}, errors.New("ir: Pronto hex has no pairs")
	}
	if len(v) != 4+2*(once+rep) {
		return Pronto{}, fmt.Errorf("ir: Pronto hex has %d words; %d once and %d repeat pairs need %d", len(v), once, rep, 4+2*(once+rep))
	}
	unit := float64(v[1]) * prontoUnit
	seq := func(words []uint32) (Frame, error) {
		if len(words) == 0 {
			return Frame{}, nil
		}
		p := make([]uint32, len(words))
		for i, w := range words {
			if w == 0 {
				return Frame{}, errors.New("ir: Pronto hex has a duration of 0")
			}
			p[i] = uint32(math.Round(float64(w) * unit))
		}
		last := p[len(p)-1]
		return Frame{Pulses: p[:len(p)-1], Gap: time.Duration(last) * time.Microsecond}, nil
	}
	o, err := seq(v[4 : 4+2*once])
	if err != nil {
		return Pronto{}, err
	}
	r, err := seq(v[4+2*once:])
	if err != nil {
		return Pronto{}, err
	}
	return Pronto{Carrier: int(math.Round(1e6 / unit)), Once: o, Repeat: r}, nil
}

// Signal gives one press as n frames: the once sequence, then the repeat
// sequence until there are n. With no once sequence, the repeat sequence
// goes n times. n < 1 is 1.
func (p Pronto) Signal(n int) Signal {
	n = max(n, 1)
	s := Signal{Carrier: p.Carrier}
	if len(p.Once.Pulses) > 0 {
		s.Frames = append(s.Frames, p.Once)
	}
	for len(s.Frames) < n && len(p.Repeat.Pulses) > 0 {
		s.Frames = append(s.Frames, p.Repeat)
	}
	if len(s.Frames) > 0 {
		s.Frames[len(s.Frames)-1].Gap = 0
	}
	return s
}
