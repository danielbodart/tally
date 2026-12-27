package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/danielbodart/tally/internal/theme"
)

var originalTheme = filepath.Join("..", "..", "examples", "original-theme.json")

// The example with the original theme gives theme.Original().
func TestOriginalThemeExample(t *testing.T) {
	c, err := loadConfig(originalTheme)
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != theme.Original() {
		t.Errorf("theme %+v\nwant  %+v", c.Theme, theme.Original())
	}
}

// The example with a theme checks, and render draws the same files as
// the example without one, with other pixels.
func TestRenderUsesTheTheme(t *testing.T) {
	f := newFixture(t)
	if code := f.run("check", "--config", originalTheme); code != 0 {
		t.Fatal(f.stderr.text())
	}
	plain, themed := t.TempDir(), t.TempDir()
	if code := f.run("render", "--config", example, "--out", plain); code != 0 {
		t.Fatal(f.stderr.text())
	}
	if code := f.run("render", "--config", originalTheme, "--out", themed); code != 0 {
		t.Fatal(f.stderr.text())
	}
	names := func(dir string) []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return out
	}
	if a, b := names(plain), names(themed); !slices.Equal(a, b) {
		t.Fatalf("files %v, want %v", b, a)
	}
	for _, name := range []string{"key-7-black.png", "dial-0-live.png", "dial-3-playing.png", "deck.png"} {
		a, err := os.ReadFile(filepath.Join(plain, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(themed, name))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(a, b) {
			t.Errorf("%s: the theme did not change it", name)
		}
	}
}
