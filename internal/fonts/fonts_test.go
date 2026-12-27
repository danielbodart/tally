package fonts

import (
	"bytes"
	"testing"
)

func TestEveryWeightHasATrueTypeFont(t *testing.T) {
	for _, w := range Weights() {
		data, ok := TTF(w)
		if !ok {
			t.Fatalf("no font for weight %d", w)
		}
		if !bytes.HasPrefix(data, []byte{0, 1, 0, 0}) {
			t.Errorf("weight %d: not a TrueType file", w)
		}
	}
}

func TestOtherWeightsHaveNoFont(t *testing.T) {
	for _, w := range []int{0, 400, 800} {
		if _, ok := TTF(w); ok {
			t.Errorf("weight %d has a font", w)
		}
	}
}

func TestLicenseIsEmbedded(t *testing.T) {
	if len(License()) < 100 {
		t.Error("no license text")
	}
}
