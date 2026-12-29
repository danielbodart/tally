package main

import (
	"bytes"
	"testing"

	"github.com/danielbodart/tally/internal/cli"
)

// The layout checks with the modules of this wiring.
func TestLayoutChecks(t *testing.T) {
	var out, errs bytes.Buffer
	if code := cli.Main("test", wiring, []string{"check", "--config", "layout.json"}, &out, &errs); code != 0 {
		t.Fatalf("code %d: %s", code, errs.String())
	}
	if out.String() != "layout.json: ok\n" {
		t.Errorf("stdout %q", out.String())
	}
}
