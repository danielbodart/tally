package status

import (
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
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
	lines := face.OutputLines(stdout)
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
var cameraFaces = map[string]face.Spec{
	"off":      {Sub: ptr("Off"), Tone: "dim"},
	"unknown":  {Sub: ptr("Unknown"), Tone: "dim"},
	"starting": {Sub: ptr("Starting"), Tone: "idle"},
	"ready":    {Sub: ptr("Ready"), Tone: "on"},
	"live":     {Sub: ptr("Live"), Tone: "active"},
	"ftb":      {Icon: config.BuiltinIcon("camera-off"), IconName: "camera-off", Sub: ptr("FTB"), Tone: "alert", Blink: true},
	// fading has no icon: a fade shows the icon of its target state.
	"fading": {Sub: ptr("Fading"), Tone: "idle"},
}

// CameraBase gives the camera key's base face: the camera icon and the
// label CAMERA, with the key's own face over them.
func CameraBase(key *config.CameraKey) face.Spec {
	return face.Merge(face.Spec{Icon: config.BuiltinIcon("camera"), IconName: "camera", Label: ptr("Camera")}, key.Face)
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
	s := cameraState(key, state)
	f := face.Select(CameraBase(key), face.States{{Name: state, Face: s}}, state)
	if state == "starting" {
		// The waiting ring of STARTING has the colour of READY.
		f.RingTone = face.FirstTone(cameraState(key, "ready").Tone, CameraBase(key).Tone)
	}
	if state == "live" {
		if app := jsfmt.Trim(use.App); app != "" {
			f.Sub, f.SubFallback = app, f.Sub
		}
	}
	if hold > 0 {
		f.Hold, f.Badge, f.SubFallback, f.RingTone = hold, view.BadgePower, "", ""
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

// cameraState gives the face of a state: the built-in face with the
// key's own face of the state over it.
func cameraState(key *config.CameraKey, state string) face.Spec {
	s := cameraFaces[state]
	if own, ok := key.States.Lookup(state); ok {
		s = face.Merge(s, own)
	}
	return s
}

// FadeTarget gives the state at the end of a fade: "ftb" on the way to
// black, else "live" or "ready", by the use of the camera.
func FadeTarget(toBlack bool, use provider.CameraUse) string {
	switch {
	case toBlack:
		return "ftb"
	case use.On:
		return "live"
	}
	return "ready"
}

// CameraFading gives the face of a fade of the camera key: the state
// "fading", with a ring to progress p (0 to 1) in the tone of the
// target state. The face has the icon of the target state when the
// state "fading" gives none. It has no badge and no words of a hold.
func CameraFading(key *config.CameraKey, target string, p float64) view.Face {
	t := cameraState(key, target)
	s := cameraState(key, "fading")
	if s.Icon == nil {
		s.Icon, s.IconName = t.Icon, t.IconName
	}
	f := face.Select(CameraBase(key), face.States{{Name: "fading", Face: s}}, "fading")
	f.Hold = max(p, minRing)
	f.RingTone = face.FirstTone(t.Tone, CameraBase(key).Tone)
	return f
}

// minRing is the ring at the start of a fade: only the faint track, so
// the face shows a ring at once.
const minRing = 0.0001
