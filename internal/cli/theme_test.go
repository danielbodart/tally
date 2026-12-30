package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/look/theme"
)

// originalTheme is the theme block that gives theme.Original(): the sizes
// of the TypeScript tally. The README shows it.
const originalTheme = `{
  "key": { "iconSize": 40, "iconAloneSize": 40, "labelSize": 17, "subSize": 13, "strokeWidth": 2.25, "iconToLabel": 11, "cornerRadius": 7, "borderWidth": 3 },
  "panel": {
    "padTop": 18, "padX": 18, "padBottom": 14, "captionSize": 13, "barHeight": 6,
    "nowPlaying": { "padTop": 16, "padX": 16, "padBottom": 14, "artistSize": 15, "barHeight": 3 }
  },
  "colors": { "running": "#FF5A5F", "warn": "#FFB000" }
}`

// withTheme gives a copy of the config at path, with the theme block
// themeJSON added at the end.
func withTheme(t *testing.T, path, themeJSON string) string {
	t.Helper()
	text := strings.TrimRight(string(readFile(t, path)), "\n")
	body, ok := strings.CutSuffix(text, "}")
	if !ok {
		t.Fatalf("%s: does not end with }", path)
	}
	out := filepath.Join(t.TempDir(), filepath.Base(path))
	if err := os.WriteFile(out, []byte(body+`, "theme": `+themeJSON+"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

// The original theme block gives theme.Original().
func TestOriginalThemeBlock(t *testing.T) {
	c, err := config.Load(withTheme(t, example, originalTheme), testMods(t))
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
	themed := withTheme(t, example, originalTheme)
	f := newFixture(t)
	if code := f.run("check", "--config", themed); code != 0 {
		t.Fatal(f.stderr.text())
	}
	plainOut, themedOut := t.TempDir(), t.TempDir()
	if code := f.run("render", "--config", example, "--out", plainOut); code != 0 {
		t.Fatal(f.stderr.text())
	}
	if code := f.run("render", "--config", themed, "--out", themedOut); code != 0 {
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
	if a, b := names(plainOut), names(themedOut); !slices.Equal(a, b) {
		t.Fatalf("files %v, want %v", b, a)
	}
	for _, name := range []string{"key-0-live.png", "key-3-live.png", "dial-0-live.png", "dial-3-playing.png", "deck.png"} {
		a, err := os.ReadFile(filepath.Join(plainOut, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(themedOut, name))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(a, b) {
			t.Errorf("%s: the theme did not change it", name)
		}
	}
}
