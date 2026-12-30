package denon

import (
	"maps"
	"slices"
)

// State is what the client knows of the receiver. Each Has field tells
// that a reply or a push set the field after the connect.
type State struct {
	// Connected tells that the client has the telnet connection.
	Connected bool

	HasPower bool
	On       bool // PWON; false is PWSTANDBY

	// Input is the code of the selected input, or "".
	Input string

	HasVolume bool
	Volume    float64 // 0 to 98, in steps of 0.5

	HasMax bool
	Max    float64

	HasMute bool
	Muted   bool

	// SoundMode is the sound mode, or "".
	SoundMode string

	// Names are the names of the inputs, from SSFUN, by code.
	Names map[string]string
	// Used tells, by code, if an input is in use (USE) or deleted
	// (DEL), from SSSOD.
	Used map[string]bool
	// UseOrder is the order of the codes in Used, as the receiver sent
	// them.
	UseOrder []string
}

// Source is one input of the input list.
type Source struct {
	Code string
	// Name is the name of the input: see State.Name.
	Name string
}

// fixedNames are the names of the inputs that the user cannot rename:
// SSFUN gives no line for them, and their codes are not easy to read.
var fixedNames = map[string]string{
	"BT":        "Bluetooth",
	"TUNER":     "Tuner",
	"IRADIO":    "Internet Radio",
	"SERVER":    "Media Server",
	"USB/IPOD":  "USB",
	"FAVORITES": "Favorites",
	"SIRIUSXM":  "SiriusXM",
}

// Name gives the name of an input: its name from SSFUN, else the
// fixed name of the input, else its code.
func (s State) Name(code string) string {
	if n, ok := s.Names[code]; ok && n != "" {
		return n
	}
	if n, ok := fixedNames[code]; ok {
		return n
	}
	return code
}

// Inputs gives the inputs in use (USE), in the order of SSSOD, with
// their names. It is empty until SSSOD replies: SSFUN also names the
// deleted inputs, so it cannot give the list.
func (s State) Inputs() []Source {
	out := []Source{}
	for _, c := range s.UseOrder {
		if s.Used[c] {
			out = append(out, Source{Code: c, Name: s.Name(c)})
		}
	}
	return out
}

// Clone gives a copy that shares no map or slice with s.
func (s State) Clone() State {
	s.Names = maps.Clone(s.Names)
	s.Used = maps.Clone(s.Used)
	s.UseOrder = slices.Clone(s.UseOrder)
	return s
}

// Apply changes the state with a message.
func (s *State) Apply(m Message) {
	switch m := m.(type) {
	case Power:
		s.HasPower, s.On = true, m.On
	case Input:
		s.Input = m.Code
	case Volume:
		s.HasVolume, s.Volume = true, m.Level
	case VolumeMax:
		s.HasMax, s.Max = true, m.Level
	case Mute:
		s.HasMute, s.Muted = true, m.On
	case SoundMode:
		s.SoundMode = m.Mode
	case InputName:
		if s.Names == nil {
			s.Names = map[string]string{}
		}
		s.Names[m.Code] = m.Name
	case InputUse:
		if s.Used == nil {
			s.Used = map[string]bool{}
		}
		if _, ok := s.Used[m.Code]; !ok {
			s.UseOrder = append(s.UseOrder, m.Code)
		}
		s.Used[m.Code] = m.Used
	}
}
