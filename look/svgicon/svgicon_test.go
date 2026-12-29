package svgicon

import (
	"strings"
	"testing"
)

// A line icon as Lucide gives it: the root sets the stroke, and the
// shapes become one stroked path on the 24-unit grid.
func TestLineIcon(t *testing.T) {
	got, err := Parse([]byte(`<!-- @license lucide-static v0.1.0 - ISC -->
<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor"
  stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
  <rect width="20" height="14" x="2" y="3" rx="2" />
  <line x1="8" x2="16" y1="21" y2="21" />
  <polyline points="9 10 12 13 15 10" />
  <circle cx="12" cy="12" r="1" />
</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	want := Icon{D: "M4 3h16a2 2 0 0 1 2 2v10a2 2 0 0 1 -2 2h-16a2 2 0 0 1 -2 -2v-10a2 2 0 0 1 2 -2z" +
		" M8 21L16 21 M9 10L12 13 15 10 M11 12a1 1 0 1 0 2 0a1 1 0 1 0 -2 0z"}
	if got != want {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
}

// A logo as Simple Icons gives it: one filled path, the default black.
// The title and the comment do not stay.
func TestFilledLogo(t *testing.T) {
	got, err := Parse([]byte(`<svg role="img" viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><!-- CC0 --><title>Logo</title>` +
		`<path d="M2 2h20v20H2z"/><path d="m4 4 2 0 0 2z"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	want := Icon{Solid: "M2 2h20v20H2z\nM4 4m0 0  2 0 0 2z"}
	if got != want {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
}

// Another grid stays, so the face can fit it in the icon box.
func TestOtherGrid(t *testing.T) {
	got, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 -960 960 960"><path d="M0-480h960"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if got.ViewBox != [4]float64{0, -960, 960, 960} || got.Solid != "M0-480h960" {
		t.Errorf("got %#v", got)
	}
	got, err = Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16px" height="16"><path d="M0 0h16v16z"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if got.ViewBox != [4]float64{0, 0, 16, 16} {
		t.Errorf("got %#v", got)
	}
}

// Editor data and hidden shapes do not draw. A shape with no fill and
// no stroke is not in the icon.
func TestIgnored(t *testing.T) {
	got, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" viewBox="0 0 24 24">` +
		`<metadata><x/></metadata><inkscape:grid/><defs><path d="M9 9h1"/></defs>` +
		`<path stroke="none" d="M0 0h24v24H0z" fill="none"/>` +
		`<path style="display:none" d="M1 1h1"/>` +
		`<g style="fill:#E21E26"><path d="M3 3h18v18H3z"/></g></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if want := (Icon{Solid: "M3 3h18v18H3z"}); got != want {
		t.Errorf("got %#v", got)
	}
}

// What Parse cannot draw the same is an error.
func TestRefused(t *testing.T) {
	for _, c := range []struct{ svg, want string }{
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#f00" d="M0 0h1"/><path fill="#00f" d="M0 0h1"/></svg>`, "more than one colour (#0000ff, #ff0000)"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#fff" d="M0 0h1"/><path d="M0 0h1"/></svg>`, "more than one colour (#000000, #ffffff)"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="url(#g)" d="M0 0h1"/></svg>`, "gradient"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g transform="scale(2)"><path d="M0 0h1"/></g></svg>`, "<g> has transform"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill-rule="evenodd" d="M0 0h1"/></svg>`, "evenodd"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><text>A</text></svg>`, "<text> is not supported"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"></svg>`, "draws nothing"},
		{`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0h1"/></svg>`, "no viewBox"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0 24"><path d="M0 0h1"/></svg>`, "no area"},
		{`<html/>`, "the root is not <svg>"},
		{`not xml`, "not SVG"},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="L0 0"/></svg>`, "does not start with a move"},
		{`<svg>` + strings.Repeat(" ", MaxBytes) + `</svg>`, "larger than 64 KiB"},
	} {
		_, err := Parse([]byte(c.svg))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.60s: got %v, want %q", c.svg, err, c.want)
		}
	}
}
