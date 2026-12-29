package platform

import "testing"

// Each provider that the engine can use is there: a nil one turns its
// feature off without a word.
func TestNewGivesEveryProvider(t *testing.T) {
	s := New(func(string) {})
	defer s.Close()
	for name, ok := range map[string]bool{
		"Audio": s.Audio != nil,
		"Media": s.Media.Media != nil, "Player": s.Player != nil, "Fade": s.Fade != nil, "Decks": s.Decks != nil,
		"Display": s.Display.Watcher != nil, "Headset": s.Headset != nil, "Mute": s.Mute != nil,
		"Recorders": s.Recorders != nil, "Sources": s.Sources != nil, "Cameras": s.Cameras != nil, "Close": s.Close != nil,
	} {
		if !ok {
			t.Errorf("no %s", name)
		}
	}
}
