package provider

import (
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

func TestShowIsTheTSShow(t *testing.T) {
	var v struct {
		Show []struct {
			Argv  []string `json:"argv"`
			Shown string   `json:"shown"`
		} `json:"show"`
	}
	golden.JSON(t, "vectors/behaviour.json", &v)
	if len(v.Show) == 0 {
		t.Fatal("no vectors")
	}
	for _, c := range v.Show {
		if got := Show(c.Argv); got != c.Shown {
			t.Errorf("Show(%q) = %q, want %q", c.Argv, got, c.Shown)
		}
	}
}
