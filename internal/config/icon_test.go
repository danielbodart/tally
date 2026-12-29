package config

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile writes a file in a new directory of the test, and gives its
// file:// URL.
func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
	return "file://" + path
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func iconConfig(u string) string { return `{"keys": [{"label": "Sky", "icon": "` + u + `"}]}` }

// An SVG file in one colour becomes the paths of the icon. A PNG file
// becomes a data URI.
func TestFileIcon(t *testing.T) {
	svg := writeFile(t, "sky.svg", []byte(`<!-- CC0 --><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M2 2h20v20H2z"/></svg>`))
	cfg, err := parseText(iconConfig(svg))
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Keys[0].(*CommandKey)
	if i := k.Face.Icon; i == nil || i.Solid != "M2 2h20v20H2z" || i.D != "" || k.Face.IconName != "" {
		t.Errorf("svg: %#v", k.Face.Icon)
	}
	pic := writeFile(t, "sky.png", pngOf(t, 64, 32))
	if cfg, err = parseText(iconConfig(pic)); err != nil {
		t.Fatal(err)
	}
	if i := cfg.Keys[0].(*CommandKey).Face.Icon; i == nil || !strings.HasPrefix(i.Image, "data:image/png;base64,iVBOR") {
		t.Errorf("png: %#v", i)
	}
	// A space in the path is %20 in the URL.
	spaced := writeFile(t, "my icon.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M2 2h1"/></svg>`))
	if _, err := parseText(iconConfig(strings.ReplaceAll(spaced, " ", "%20"))); err != nil {
		t.Error(err)
	}
}

// A bad file is a clear error at the icon's path in the config.
func TestFileIconErrors(t *testing.T) {
	dir := t.TempDir()
	two := writeFile(t, "two.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#f00" d="M0 0h1"/><path fill="#0f0" d="M0 0h1"/></svg>`))
	for _, c := range []struct{ url, want string }{
		{"file://" + dir + "/none.svg", "config.keys[0].icon: icon file: cannot read " + dir + "/none.svg: no such file or directory"},
		{two, "more than one colour (#00ff00, #ff0000); an SVG icon has one colour, so use a PNG for a logo in colour"},
		{writeFile(t, "big.png", pngOf(t, 600, 10)), "icon file: the PNG is 600x10 px; the largest is 512x512"},
		{writeFile(t, "bad.png", append(pngOf(t, 8, 8)[:20:20], 0)), "icon file: bad PNG"},
		{writeFile(t, "huge.svg", bytes.Repeat([]byte(" "), 600*1024)), "larger than 64 KiB"},
		{"file://host/x.svg", `icon file: a file:// URL has no host but localhost, not "host"`},
		{"file:///a%2fb.svg", "escapes a /"},
		{"file:///a.svg?x", "no query"},
	} {
		_, err := parseText(iconConfig(c.url))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.url, err, c.want)
		}
	}
}
