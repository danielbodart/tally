package status

import (
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

func ptr(s string) *string { return &s }

// atemFaces are the faces of the ATEM key's states.
var atemFaces = map[provider.FadeState]face.Spec{
	provider.FadeLive:       {Sub: ptr("Live"), Tone: "idle"},
	provider.FadeBlack:      {Sub: ptr("Black"), Tone: "alert"},
	provider.FadeTransition: {Sub: ptr("Fading"), Tone: "pending"},
	provider.FadeOffline:    {Sub: ptr("Offline"), Tone: "dim"},
}

// AtemBase gives the ATEM key's base face: the fade-to-black icon and
// label, with the key's own face over them.
func AtemBase(key *config.AtemKey) face.Spec {
	base := face.Spec{Icon: config.BuiltinIcon("fade-to-black"), IconName: "fade-to-black", Label: ptr("Fade to black")}
	return face.Merge(base, key.Face)
}

// AtemFace gives the ATEM key's face for a fade state. A "default" state
// in the config is not used. The field {state} is the fade state.
func AtemFace(key *config.AtemKey, st provider.FadeState) view.Face {
	base := AtemBase(key)
	s := atemFaces[st]
	if own, ok := key.States.Lookup(string(st)); ok {
		s = face.Merge(s, own)
	}
	return face.Select(base, face.States{{Name: string(st), Face: s}}, state.New(string(st), "state", string(st)))
}
