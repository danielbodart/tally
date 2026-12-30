package app

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/cli"
)

// The order of the wiring is the order of the overlays (see the package
// doc): the camera before the audio module, the audio module before the
// headset. The test wiring of internal/cli uses the same order.
func TestWiringOrder(t *testing.T) {
	sys := New(func(string) {})
	if sys.Close != nil {
		defer sys.Close()
	}
	var got []string
	for _, m := range sys.Modules {
		got = append(got, m.Name())
	}
	want := []string{"command", "atem", "denon", "camera", "audio", "headset", "media", "display", "cec", "ir", "hid"}
	if !slices.Equal(got, want) {
		t.Errorf("modules %v, want %v", got, want)
	}
	if sys.Decks == nil {
		t.Error("no decks")
	}
}

// The binary's wiring checks Dan's desk, and it opens no driver to do so.
func TestCheckTheDesk(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "desk.json")
	var out, errs bytes.Buffer
	if code := cli.Main("test", New, []string{"check", "--config", path}, &out, &errs); code != 0 {
		t.Fatalf("code %d: %s", code, errs.String())
	}
	if want := path + ": ok\n"; out.String() != want {
		t.Errorf("stdout %q, want %q", out.String(), want)
	}
}
