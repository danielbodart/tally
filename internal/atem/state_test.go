package atem

import "testing"

func TestStateApply(t *testing.T) {
	var s State
	must := func(c Command) {
		t.Helper()
		if err := s.apply(c); err != nil {
			t.Fatal(err)
		}
	}
	// Before _top the switcher has no mix effects: FtbS is ignored, as in
	// atem-connection.
	must(Command{Name: "FtbS", Data: []byte{0, 1, 0, 0}})
	if s.FadeToBlack[0].Known {
		t.Fatal("FtbS before _top must not count")
	}
	must(Command{Name: "_ver", Data: []byte{0, 2, 0, 30}})
	must(Command{Name: "_top", Data: []byte{1, 8, 1}})
	must(Command{Name: "FtbP", Data: []byte{0, 25}})
	want := FadeToBlack{Known: true, Rate: 25}
	if s.FadeToBlack[0] != want || s.ProtocolVersion != 0x0002001e || s.MixEffects != 1 {
		t.Fatalf("got %+v", s)
	}
	must(Command{Name: "FtbS", Data: []byte{0, 0, 1, 12}})
	want.FadeState = FadeState{InTransition: true, FramesRemaining: 12}
	if s.FadeToBlack[0] != want {
		t.Fatalf("got %+v", s.FadeToBlack[0])
	}
	// Mix effect 1 is not on this switcher.
	must(Command{Name: "FtbS", Data: []byte{1, 1, 0, 0}})
	if s.FadeToBlack[1].Known {
		t.Fatal("FtbS of a missing mix effect must not count")
	}
	// Other commands do not change the state.
	before := s
	must(Command{Name: "PrgI", Data: []byte{0, 0, 0, 1}})
	must(Command{Name: "InCm"})
	if s != before {
		t.Fatal("an unknown command changed the state")
	}
	// A version starts a new state.
	must(Command{Name: "_ver", Data: []byte{0, 2, 0, 31}})
	if s != (State{ProtocolVersion: 0x0002001f}) {
		t.Fatalf("got %+v", s)
	}
	if err := s.apply(Command{Name: "_top"}); err == nil {
		t.Fatal("empty _top must fail")
	}
	if err := s.apply(Command{Name: "_ver", Data: []byte{1}}); err == nil {
		t.Fatal("short _ver must fail")
	}
	if s.ProtocolVersion != 0x0002001f {
		t.Fatal("a failed command changed the state")
	}
}

func TestEventKindString(t *testing.T) {
	for k, want := range map[EventKind]string{Connected: "connected", Disconnected: "disconnected", Received: "received", 9: "unknown"} {
		if k.String() != want {
			t.Errorf("%d: %q", k, k.String())
		}
	}
}
