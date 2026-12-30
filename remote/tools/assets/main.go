// Command assets draws the images of the remote's prototype with the look
// of tally: the same faces as the deck, with a small black gap round each.
//
//	go run ./remote/tools/assets remote/src/assets
//
// It writes the key faces (faces.rle, 120 x 120) and the page titles
// (titles.rle, 240 x 26), with their names in the same order (*.txt).
// Each image is runs of equal pixels: the length less one, then RGB565.
// When the remote gets its images from tally, this tool goes.
package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// inset is the black edge of each key: two keys side by side have twice
// as much between them.
const inset = 2

type named struct {
	name string
	face view.Face
}

func faces() []named {
	var out []named
	add := func(name, icon string, f view.Face) {
		if f.Tone == "" {
			f.Tone = "idle"
		}
		if icon != "" {
			i, ok := theme.IconOf(icon)
			if !ok {
				panic("no icon " + icon)
			}
			f.Icon = &i
		}
		out = append(out, named{name, f})
	}
	// The states of examples/avdeck/layout.json.
	for _, s := range []struct{ name, icon, color, off string }{
		{"sky", "sky", "#0A84FF", "ASLEEP"}, {"googletv", "google", "", "ASLEEP"}, {"bluray", "dvd", "", "ASLEEP"},
		{"switch", "nintendo-switch", "#E60012", "ASLEEP"}, {"pc", "steam", "#C7D5E0", "READY"}, {"playstation", "playstation", "#0070D1", "OFF"},
	} {
		add(s.name+"-asleep", s.icon, view.Face{Sub: s.off, Tone: "dim"})
		add(s.name+"-warming", s.icon, view.Face{Sub: "WARMING", Tone: "pending"})
		add(s.name+"-live", s.icon, view.Face{Sub: "LIVE", Tone: "active", IconColor: s.color})
	}
	add("alloff-on", "power", view.Face{Sub: "ON"})
	add("alloff-off", "power", view.Face{Sub: "OFF", Tone: "dim"})
	for i := 1; i <= 8; i++ {
		add(fmt.Sprintf("alloff-hold%d", i), "power", view.Face{Sub: "ON", Hold: float64(i) / 8})
	}
	add("lights-off", "bulb", view.Face{Sub: "OFFLINE", Tone: "dim"})
	add("prev", "previous", view.Face{Sub: "PREV"})
	add("next", "next", view.Face{Sub: "NEXT"})
	add("top", "menu", view.Face{Sub: "TOP MENU"})
	add("popup", "menu", view.Face{Sub: "POP-UP"})
	for _, m := range []string{"Movie", "Music", "Stereo", "Game", "Direct"} {
		add(strings.ToLower(m), "", view.Face{Label: m})
		add(strings.ToLower(m)+"-live", "", view.Face{Label: m, Tone: "active"})
	}
	return out
}

func main() {
	dir := os.Args[1]
	m, err := textwidth.New()
	check(err)
	ras, err := raster.New()
	check(err)
	l := theme.Defaults()
	l.Key.LiveStyle = theme.LiveOutline
	l.Colors.Active, l.Colors.Pending = "#FFFFFF", "#F0962E"
	r := render.Renderer{M: m, Layout: l}

	var names []string
	var data []byte
	draw := func(name, svg string) {
		img, err := ras.Rasterize(svg, 1)
		check(err)
		names = append(names, name)
		data = append(data, runs(img)...)
	}
	write := func(file string) {
		check(os.WriteFile(filepath.Join(dir, file+".rle"), data, 0o644))
		check(os.WriteFile(filepath.Join(dir, file+".txt"), []byte(strings.Join(names, "\n")+"\n"), 0o644))
		fmt.Println(file, len(names), "images,", len(data), "bytes")
		names, data = nil, nil
	}
	for _, f := range faces() {
		draw(f.name, r.Key(view.Key{Kind: view.KeyFace, Face: f.face, Area: view.KeyArea{Inset: inset}}))
	}
	write("faces")
	for _, t := range []string{"Sources", "Transport", "Menus", "Trackpad", "Sound"} {
		draw(strings.ToLower(t), `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="26" viewBox="0 0 240 26"><rect width="240" height="26" fill="#000000"/>`+
			`<text x="8" y="19" font-family="`+theme.FontFamily+`" font-size="17" font-weight="600" letter-spacing="1" fill="#A6A8AE">`+strings.ToUpper(t)+`</text></svg>`)
	}
	write("titles")
}

func runs(img *image.NRGBA) []byte {
	var out []byte
	var last uint16
	n := 0
	flush := func() {
		if n > 0 {
			out = append(out, byte(n-1), byte(last), byte(last>>8))
		}
	}
	for i := 0; i < len(img.Pix); i += 4 {
		// Over black, for the round corners.
		a := uint32(img.Pix[i+3])
		// To the nearest step: a cut makes the dark greys green.
		c := func(k int, top uint32) uint16 { return uint16((uint32(img.Pix[i+k])*a/255*top + 127) / 255) }
		v := c(0, 31)<<11 | c(1, 63)<<5 | c(2, 31)
		if n == 0 || v != last || n == 256 {
			flush()
			last, n = v, 0
		}
		n++
	}
	flush()
	return out
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
