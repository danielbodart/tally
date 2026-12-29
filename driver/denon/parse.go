package denon

import (
	"math"
	"strconv"
	"strings"
)

// Message is one parsed line from the receiver: a reply to a query, or
// a push event. The receiver sends the same lines for both. Read it with
// a type switch.
type Message interface{ isMessage() }

// Power is "PWON" or "PWSTANDBY": the power of the receiver.
type Power struct{ On bool }

// MainZone is "ZMON" or "ZMOFF": the power of the main zone.
type MainZone struct{ On bool }

// Input is "SI<code>": the selected input, for example "SAT/CBL". The
// receiver keeps it in standby.
type Input struct{ Code string }

// Volume is "MV<level>": the master volume on the receiver's 0 to 98
// scale, in steps of 0.5. "MV45" is 45, "MV455" is 45.5. dB is the
// level minus 80.
type Volume struct{ Level float64 }

// VolumeMax is "MVMAX <level>": the highest volume that the receiver
// accepts.
type VolumeMax struct{ Level float64 }

// Mute is "MUON" or "MUOFF".
type Mute struct{ On bool }

// SoundMode is "MS<mode>", for example "STEREO" or "DOLBY SURROUND".
// "MSQUICK<n>" and "MSSMART<n>" are the quick select memories, not a
// sound mode: they parse as Other.
type SoundMode struct{ Mode string }

// InputName is "SSFUN<code> <name>": the name that the user gave to an
// input in the receiver's menu.
type InputName struct{ Code, Name string }

// InputUse is "SSSOD<code> USE" or "SSSOD<code> DEL": an input in use,
// or deleted from the receiver's input list.
type InputUse struct {
	Code string
	Used bool
}

// Other is a line that the client does not parse, for example "SVOFF"
// or "PSBAS 50".
type Other struct{ Line string }

func (Power) isMessage()     {}
func (MainZone) isMessage()  {}
func (Input) isMessage()     {}
func (Volume) isMessage()    {}
func (VolumeMax) isMessage() {}
func (Mute) isMessage()      {}
func (SoundMode) isMessage() {}
func (InputName) isMessage() {}
func (InputUse) isMessage()  {}
func (Other) isMessage()     {}

// Parse reads one line, without its CR.
func Parse(line string) Message {
	other := Other{Line: line}
	switch {
	case line == "PWON":
		return Power{On: true}
	case line == "PWSTANDBY":
		return Power{On: false}
	case line == "ZMON":
		return MainZone{On: true}
	case line == "ZMOFF":
		return MainZone{On: false}
	case line == "MUON":
		return Mute{On: true}
	case line == "MUOFF":
		return Mute{On: false}
	case strings.HasPrefix(line, "MVMAX"):
		if l, ok := ParseLevel(strings.TrimSpace(line[len("MVMAX"):])); ok {
			return VolumeMax{Level: l}
		}
	case strings.HasPrefix(line, "MV"):
		if l, ok := ParseLevel(line[len("MV"):]); ok {
			return Volume{Level: l}
		}
	case strings.HasPrefix(line, "SI") && len(line) > 2:
		return Input{Code: line[2:]}
	case strings.HasPrefix(line, "MSQUICK"), strings.HasPrefix(line, "MSSMART"):
		// The quick select memory of Denon (MSQUICK1 to 4) and the smart
		// select of Marantz: not a sound mode.
		return other
	case strings.HasPrefix(line, "MS") && len(line) > 2:
		return SoundMode{Mode: line[2:]}
	case strings.HasPrefix(line, "SSFUN"):
		code, name, ok := strings.Cut(line[len("SSFUN"):], " ")
		if ok && code != "" && code != "END" {
			return InputName{Code: code, Name: strings.TrimSpace(name)}
		}
	case strings.HasPrefix(line, "SSSOD"):
		code, use, ok := strings.Cut(line[len("SSSOD"):], " ")
		if ok && code != "" && (use == "USE" || use == "DEL") {
			return InputUse{Code: code, Used: use == "USE"}
		}
	}
	return other
}

// ParseLevel reads a volume level as the receiver writes it: two
// digits are whole steps ("45" is 45), three digits end in a half step
// ("455" is 45.5).
func ParseLevel(s string) (float64, bool) {
	if len(s) < 1 || len(s) > 3 {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || s[0] == '-' || s[0] == '+' {
		return 0, false
	}
	if len(s) == 3 {
		return float64(n) / 10, true
	}
	return float64(n), true
}

// FormatLevel writes a level as the receiver reads it, after "MV": 45
// is "45", 45.5 is "455", 5 is "05". It rounds to the nearest half step
// and keeps the level in 0 to 98.
func FormatLevel(level float64) string {
	halves := int(math.Round(max(0, min(98, level)) * 2))
	whole := strconv.Itoa(halves / 2)
	if len(whole) < 2 {
		whole = "0" + whole
	}
	if halves%2 == 1 {
		return whole + "5"
	}
	return whole
}
