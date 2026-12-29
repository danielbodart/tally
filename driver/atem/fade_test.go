package atem

import (
	"bytes"
	"testing"
)

func TestFadeAutoIsFtbA(t *testing.T) {
	c := FadeAuto(0)
	if c.Name != "FtbA" || !bytes.Equal(c.Data, []byte{0, 0, 0, 0}) {
		t.Fatalf("got %+v", c)
	}
	payload := appendCommand(nil, FadeAuto(1))
	if want := []byte{0, 12, 0, 0, 'F', 't', 'b', 'A', 1, 0, 0, 0}; !bytes.Equal(payload, want) {
		t.Fatalf("payload %x, want %x", payload, want)
	}
}

func TestFadeRateIsFtbC(t *testing.T) {
	c := FadeRate(1, 25)
	if c.Name != "FtbC" || !bytes.Equal(c.Data, []byte{1, 1, 25, 0}) {
		t.Fatalf("got %+v", c)
	}
}

func TestParseFadeState(t *testing.T) {
	cases := []struct {
		data []byte
		me   uint8
		want FadeState
	}{
		{[]byte{0, 0, 0, 0}, 0, FadeState{}},
		{[]byte{0, 1, 0, 0}, 0, FadeState{FullyBlack: true}},
		{[]byte{1, 0, 1, 17}, 1, FadeState{InTransition: true, FramesRemaining: 17}},
		// Only 1 means true, as in atem-connection.
		{[]byte{0, 2, 2, 0, 99}, 0, FadeState{}},
	}
	for _, c := range cases {
		me, got, err := ParseFadeState(c.data)
		if err != nil || me != c.me || got != c.want {
			t.Errorf("ParseFadeState(%x) = %d, %+v, %v", c.data, me, got, err)
		}
	}
	if _, _, err := ParseFadeState([]byte{0, 1, 0}); err == nil || err.Error() != "atem: command FtbS has 3 bytes of data, needs 4" {
		t.Fatalf("short data gave %v", err)
	}
}

func TestParseFadeRate(t *testing.T) {
	me, rate, err := ParseFadeRate([]byte{0, 30, 0, 0})
	if err != nil || me != 0 || rate != 30 {
		t.Fatalf("got %d, %d, %v", me, rate, err)
	}
	if _, _, err := ParseFadeRate([]byte{0}); err == nil {
		t.Fatal("short data must fail")
	}
}
