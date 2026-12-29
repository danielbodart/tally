package panel

import (
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

// vectors are the panel cases of vectors/status.json.
type vectors struct {
	ParseLevel []struct {
		Stdout string
		Level  *struct {
			Value float64
			Muted bool
		}
	}
	ParseBalance []struct {
		Stdout  string
		Balance *float64
	}
}

func load(t *testing.T) vectors {
	var v vectors
	golden.JSON(t, "vectors/status.json", &v)
	return v
}

func TestParseLevel(t *testing.T) {
	for _, c := range load(t).ParseLevel {
		v, muted, ok := ParseLevel(c.Stdout)
		if ok != (c.Level != nil) || ok && (v != c.Level.Value || muted != c.Level.Muted) {
			t.Errorf("%q: got %v %v %v, want %+v", c.Stdout, v, muted, ok, c.Level)
		}
	}
}

func TestParseBalance(t *testing.T) {
	for _, c := range load(t).ParseBalance {
		v, ok := ParseBalance(c.Stdout)
		if ok != (c.Balance != nil) || ok && v != *c.Balance {
			t.Errorf("%q: got %v %v, want %v", c.Stdout, v, ok, c.Balance)
		}
	}
}
