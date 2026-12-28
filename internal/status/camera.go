package status

import (
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/jsfmt"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

// The faces of the camera key: the power of the camera and the fade to
// black of its ATEM, on one key. See "The camera key" in the README.

// Power is what the power status of a camera key tells.
type Power int

const (
	// PowerUnknown: the status did not run yet, failed, or printed
	// something else.
	PowerUnknown Power = iota
	PowerOn
	PowerOff
)

// ParsePower reads the power status: the first word of the first line,
// "on" or "off", in any case.
func ParsePower(stdout string) Power {
	lines := OutputLines(stdout)
	if len(lines) == 0 {
		return PowerUnknown
	}
	word := lines[0]
	if i := strings.IndexFunc(word, jsfmt.IsSpace); i >= 0 {
		word = word[:i]
	}
	switch asciiLower(word) {
	case "on":
		return PowerOn
	case "off":
		return PowerOff
	}
	return PowerUnknown
}

// CameraState gives the state of a camera key:
//   - "off": the power status says off. This wins over the ATEM, which
//     tells that it is gone only some seconds after the power.
//   - "ftb": the ATEM's program is black, or it fades.
//   - "live": the program is on air, and a program uses the camera.
//   - "ready": the program is on air, and no program uses the camera.
//   - "starting": the power is on and the ATEM is not connected yet.
//   - "unknown": the power is not known and the ATEM is not connected.
func CameraState(p Power, f provider.FadeState, use provider.CameraUse) string {
	switch {
	case p == PowerOff:
		return "off"
	case f == provider.FadeBlack || f == provider.FadeTransition:
		return "ftb"
	case f == provider.FadeLive && use.On:
		return "live"
	case f == provider.FadeLive:
		return "ready"
	case p == PowerOn:
		return "starting"
	}
	return "unknown"
}

// cameraFaces are the built-in faces of the camera key's states.
var cameraFaces = map[string]config.Face{
	"off":      {Sub: ptr("Off"), Tone: "dim"},
	"unknown":  {Sub: ptr("Unknown"), Tone: "dim"},
	"starting": {Sub: ptr("Starting"), Tone: "on-soft"},
	"ready":    {Sub: ptr("Ready"), Tone: "on"},
	"live":     {Sub: ptr("Live"), Tone: "active"},
	"ftb":      {Icon: config.BuiltinIcon("camera-off"), IconName: "camera-off", Sub: ptr("FTB"), Tone: "alert", Blink: true},
}

// CameraBase gives the camera key's base face: the camera icon and the
// label CAMERA, with the key's own face over them.
func CameraBase(key *config.CameraKey) config.Face {
	return Merge(config.Face{Icon: config.BuiltinIcon("camera"), IconName: "camera", Label: ptr("Camera")}, key.Face)
}

// The words of a hold, by its progress: HOLD in the first half of the
// ring, OFF? in the second half, OFF when the long press acted.
const (
	holdWord, holdSure, holdDone = "Hold", "Off?", "Off"
)

// CameraFace gives the camera key's face for a state. In the state
// "live", the state word is the name of the program that uses the camera,
// with the state's word as the fallback when the name is too wide or
// not known. hold is the progress of a long press, 0 to 1 (0: none):
// the face then has the ring and a power badge, and the words of the
// hold. At 1, the icon is the crossed-out camera.
func CameraFace(key *config.CameraKey, state string, use provider.CameraUse, hold float64) view.Face {
	s := cameraFaces[state]
	if own, ok := key.States.Lookup(state); ok {
		s = Merge(s, own)
	}
	f := SelectFace(CameraBase(key), config.States{{Name: state, Face: s}}, state)
	if state == "live" {
		if app := jsfmt.Trim(use.App); app != "" {
			f.Sub, f.SubFallback = app, f.Sub
		}
	}
	if hold > 0 {
		f.Hold, f.Badge, f.SubFallback = hold, view.BadgePower, ""
		switch {
		case hold >= 1:
			f.Sub, f.Icon = holdDone, config.BuiltinIcon("camera-off")
		case hold >= 0.5:
			f.Sub = holdSure
		default:
			f.Sub = holdWord
		}
	}
	return f
}
