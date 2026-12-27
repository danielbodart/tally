package jsfmt

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

// value is a float64 as the recorder wrote it: the IEEE bits in hex.
type value string

func (v value) float(t *testing.T) float64 {
	b, err := strconv.ParseUint(string(v), 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	return math.Float64frombits(b)
}

type vectors struct {
	String []struct {
		Bits value  `json:"bits"`
		S    string `json:"s"`
	} `json:"string"`
	Round []struct {
		Bits  value `json:"bits"`
		RBits value `json:"rbits"`
	} `json:"round"`
	N []struct {
		Bits value  `json:"bits"`
		N    string `json:"n"`
	} `json:"n"`
	Round4 []struct {
		Bits value  `json:"bits"`
		S    string `json:"s"`
	} `json:"round4"`
	Round6 []struct {
		Bits value  `json:"bits"`
		S    string `json:"s"`
	} `json:"round6"`
	Number []struct {
		S    string `json:"s"`
		Bits value  `json:"bits"`
	} `json:"number"`
}

func load(t *testing.T) vectors {
	var v vectors
	golden.JSON(t, "vectors/jsfmt.json", &v)
	if len(v.String) == 0 || len(v.Number) == 0 {
		t.Fatal("no vectors")
	}
	return v
}

func TestStringIsJavaScripts(t *testing.T) {
	for _, c := range load(t).String {
		v := c.Bits.float(t)
		if got := String(v); got != c.S {
			t.Errorf("String(%v) = %q, want %q", v, got, c.S)
		}
	}
}

func TestRoundIsMathRound(t *testing.T) {
	for _, c := range load(t).Round {
		v := c.Bits.float(t)
		if got, want := math.Float64bits(Round(v)), math.Float64bits(c.RBits.float(t)); got != want {
			t.Errorf("Round(%v) = %v, want %v", v, Round(v), c.RBits.float(t))
		}
	}
}

func TestNAndRoundTo(t *testing.T) {
	v := load(t)
	for _, c := range v.N {
		if got := N(c.Bits.float(t)); got != c.N {
			t.Errorf("N(%v) = %q, want %q", c.Bits.float(t), got, c.N)
		}
	}
	for _, c := range v.Round4 {
		if got := String(RoundTo(c.Bits.float(t), 10000)); got != c.S {
			t.Errorf("RoundTo(%v, 1e4) = %q, want %q", c.Bits.float(t), got, c.S)
		}
	}
	for _, c := range v.Round6 {
		if got := String(RoundTo(c.Bits.float(t), 1e6)); got != c.S {
			t.Errorf("RoundTo(%v, 1e6) = %q, want %q", c.Bits.float(t), got, c.S)
		}
	}
}

func TestNumberIsJavaScripts(t *testing.T) {
	for _, c := range load(t).Number {
		want := c.Bits.float(t)
		got := Number(c.S)
		if math.IsNaN(want) {
			if !math.IsNaN(got) {
				t.Errorf("Number(%q) = %v, want NaN", c.S, got)
			}
			continue
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Errorf("Number(%q) = %v, want %v", c.S, got, want)
		}
	}
}

func TestUpperIsToUpperCase(t *testing.T) {
	var table [][2]json.RawMessage
	golden.JSON(t, "vectors/upper.json", &table)
	changed := map[rune]bool{}
	for _, e := range table {
		var cp rune
		var to []rune
		if err := json.Unmarshal(e[0], &cp); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(e[1], &to); err != nil {
			t.Fatal(err)
		}
		changed[cp] = true
		if got := Upper(string(cp)); got != string(to) {
			t.Errorf("Upper(%U) = %q, want %q", cp, got, string(to))
		}
	}
	for r := rune(0); r <= 0x10ffff; r++ {
		if r >= 0xd800 && r <= 0xdfff || changed[r] {
			continue
		}
		if got := Upper(string(r)); got != string(r) {
			t.Errorf("Upper(%U) = %q, want it kept", r, got)
		}
	}
	if got := Upper("Straße café"); got != "STRASSE CAFÉ" {
		t.Errorf("Upper = %q", got)
	}
}

func TestTrim(t *testing.T) {
	if got := Trim("\u00a0\ufeff a b \u3000\n"); got != "a b" {
		t.Errorf("Trim = %q", got)
	}
	if got := TrimEnd("  a  "); got != "  a" {
		t.Errorf("TrimEnd = %q", got)
	}
}
