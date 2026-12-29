package textwidth

import (
	"math"
	"strconv"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

type width struct {
	Text          string  `json:"text"`
	Size          float64 `json:"size"`
	Weight        int     `json:"weight"`
	LetterSpacing float64 `json:"letterSpacing"`
	Width         float64 `json:"width"`
	Bits          string  `json:"bits"`
}

// G2: every width the TS measured, to the float64 bit.
func TestWidthsAreTheBitsOfTheTS(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	var ws []width
	golden.JSON(t, "widths.json", &ws)
	bad, worst := 0, 0.0
	for _, w := range ws {
		want, err := strconv.ParseUint(w.Bits, 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		got := m.Width(w.Text, w.Size, w.Weight, w.LetterSpacing)
		if math.Float64bits(got) != want {
			bad++
			worst = math.Max(worst, math.Abs(got-math.Float64frombits(want)))
			if bad <= 20 {
				t.Errorf("%q %v/%d/%v: got %v, want %v", w.Text, w.Size, w.Weight, w.LetterSpacing, got, math.Float64frombits(want))
			}
		}
	}
	t.Logf("%d widths, %d differ, largest difference %g px", len(ws), bad, worst)
}

func TestAnUnknownWeightPanics(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	m.Width("A", 10, 400, 0)
}
