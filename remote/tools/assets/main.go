// Command assets makes the shapes of the remote's own screens, and faces
// for its tests, with the look of tally:
//
//	go run ./remote/tools/assets remote/src/assets/look.bin remote/tools/faces.txt [remote/src/bench.vec]
//
// tally sends all other pictures. look.bin has the letters and the panels
// of the info screen and of the "No connection" screen, as remote/src/look.zig
// reads them, and at its end the colours. faces.txt has a face and its shapes as blocks of
// internal/player/wire, one in each line, for remote/tools/emulate.py.
package main

import (
	"compress/flate"
	"encoding/binary"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/wire"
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
		{"sky", "sky", "#0A84FF", view.StandbyWord}, {"googletv", "google", "", view.StandbyWord}, {"bluray", "dvd", "", view.StandbyWord},
		{"switch", "nintendo-switch", "#E60012", view.StandbyWord}, {"pc", "steam", "#C7D5E0", view.ReadyWord}, {"playstation", "playstation", "#0070D1", view.StandbyWord},
	} {
		add(s.name+"-standby", s.icon, view.Face{Sub: s.off, Tone: "dim"})
		add(s.name+"-warming", s.icon, view.Face{Sub: view.RunningWord, Tone: theme.RunningTone})
		add(s.name+"-ring", s.icon, view.Face{Sub: view.RunningWord, Tone: theme.RunningTone, Hold: 1, RingTone: theme.RunningTone}) // the end of the ring that goes round
		add(s.name+"-live", s.icon, view.Face{Sub: view.LiveWord, Tone: "active", IconColor: s.color})
	}
	add("alloff-on", "power", view.Face{Sub: "ON"})
	add("alloff-off", "power", view.Face{Sub: view.StandbyWord, Tone: "dim"})
	for i := 1; i <= 8; i++ {
		add(fmt.Sprintf("alloff-hold%d", i), "power", view.Face{Sub: "ON", Hold: float64(i) / 8})
	}
	add("lights-off", "bulb", view.Face{Sub: view.OfflineWord, Tone: "dim"})
	add("top", "menu", view.Face{Sub: "TOP MENU"})
	add("popup", "menu", view.Face{Sub: "POP-UP"})
	for _, m := range []string{"Movie", "Music", "Stereo", "Game", "Direct"} {
		add(strings.ToLower(m), "", view.Face{Label: m, Sub: "SOUND"})
		add(strings.ToLower(m)+"-live", "", view.Face{Label: m, Sub: "SOUND", Tone: "active"})
	}
	return out
}

func main() {
	m, err := textwidth.New()
	check(err)
	ras, err := raster.New()
	check(err)
	l := theme.Defaults()
	l.Key.LiveStyle = theme.LiveOutline
	l.Key.LiveDot = true
	l.Colors.Active = "#FFFFFF"
	r := render.Renderer{M: m, Layout: l}

	check(os.WriteFile(os.Args[1], look(m, ras), 0o644))
	check(os.WriteFile(os.Args[2], testFaces(r, ras), 0o644))
	if len(os.Args) > 3 {
		vectors(os.Args[3], r, ras)
	}
}

// The colours of tally. track and thin are only on the remote.
var (
	colors           = theme.Defaults().Colors
	idle, _          = colors.Tone("idle")
	panel, dim, word = idle.BG, idle.Sub, idle.Label
	green            = colors.Base().LCD.Level
)

const track, thin = "#0E0F11", "#4A4D54"

// palette is the end of look.bin: the colours that look.zig names, in its
// order.
var palette = []string{word, dim, thin, green, colors.BatteryLowColor(), colors.BatteryCriticalColor(), panel}

func rect(x, y, w, h, rx float64, fill string) string {
	return fmt.Sprintf(`<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s"/>`, x, y, w, h, rx, fill)
}
func text(x, y, size float64, weight int, fill, s string) string {
	return fmt.Sprintf(`<text x="%g" y="%g" font-family="%s" font-size="%g" font-weight="%d" fill="%s">%s</text>`, x, y, theme.FontFamily, size, weight, fill, strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s))
}

// svg is a picture with space round it, so that nothing is cut.
func svg(body string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="320" viewBox="0 0 240 320">` + body + `</svg>`
}

// look gives the fonts and the pictures. A table of offsets comes first:
// 95 letters, from the space on, for each font, and then the pictures. A
// letter or a picture is its width in steps, the count of its shapes, and
// for each one: X, Y, colour, alpha, length and bytes.
func look(m *textwidth.Measurer, ras *raster.Rasterizer) []byte {
	const ascii = 95
	fonts := []struct {
		size    float64
		weight  int
		letters string // empty: all
	}{
		{54, 700, "0123456789?"}, {24, 600, "%"}, {20, 600, ""}, {17, 600, ""}, {17, 500, ""},
	}
	label := func(x, y float64, s string) string { return text(x, y, 14, 600, dim, s) }
	cell := func(x, y float64, s string) string {
		return rect(x+2, y+2, 116, 48, 10, panel) + label(x+12, y+20, s)
	}
	pictures := []string{
		// The info screen, without its values.
		rect(2, 2, 236, 86, 10, panel) + rect(16, 70, 208, 7, 3.5, track) +
			cell(0, 88, "TALLY") + cell(120, 88, "LINK") + cell(0, 140, "MEMORY") + cell(120, 140, "STORAGE") +
			cell(0, 192, "UPTIME") + cell(120, 192, "SCROLL") + cell(0, 244, "RADIO") + cell(120, 244, "TILT") +
			`<path d="M180 251v38 M161 270h38" fill="none" stroke="` + thin + `" stroke-width="1.5" stroke-linecap="round"/>` +
			`<circle cx="180" cy="270" r="14" fill="none" stroke="` + thin + `" stroke-width="1.5"/>` +
			text(8, 313, 17, 600, dim, "THIS REMOTE"),
		rect(2, 102, 236, 90, 10, panel),   // behind "No connection"
		rect(0, 0, 208, 7, 3.5, green),     // the battery, cut at its value
		rect(0, 0, 7, 7, 3.5, word),        // the end of the battery, and the dot of a page
		rect(0, 0, 9, 9, 4.5, theme.Amber), // the mark of a warning
		rect(0, 0, 10, 10, 5, green),       // the dot of the tilt
	}
	table := make([]byte, 2*(ascii*len(fonts)+len(pictures)))
	var data []byte
	add := func(n int, body string, x, y int, width float64) {
		binary.LittleEndian.PutUint16(table[2*n:], uint16(len(table)+len(data)))
		ps, err := ras.Vectors(svg(body), 1)
		check(err)
		data = le.AppendUint16(data, uint16(width*raster.VectorUnit+0.5))
		data = append(data, byte(len(ps)))
		for _, p := range ps {
			data = le.AppendUint16(data, uint16(int16(p.X-x*raster.VectorUnit)))
			data = le.AppendUint16(data, uint16(int16(p.Y-y*raster.VectorUnit)))
			data = append(le.AppendUint16(data, p.RGB565()), p.Alpha)
			data = append(le.AppendUint16(data, uint16(len(p.Shape))), p.Shape...)
		}
	}
	for f, font := range fonts {
		for c := range ascii {
			s := string(rune(' ' + c))
			if font.letters == "" || strings.Contains(font.letters, s) {
				body := ""
				if s != " " {
					body = text(20, 100, font.size, font.weight, word, s)
				}
				add(f*ascii+c, body, 20, 100, m.Width(s, font.size, font.weight, 0))
			}
		}
	}
	for n, p := range pictures {
		add(len(fonts)*ascii+n, p, 0, 0, 0)
	}
	for _, c := range palette {
		ps, err := ras.Vectors(svg(rect(0, 0, 1, 1, 0, c)), 1)
		check(err)
		data = le.AppendUint16(data, ps[0].RGB565())
	}
	out := append(table, data...)
	if len(out) > 0xffff {
		panic("look.bin is too large for its table")
	}
	fmt.Println("look:", len(out), "bytes")
	return out
}

var le = binary.LittleEndian

// testFaces gives the faces of the tests: "shape BYTES" or "NAME BYTES".
func testFaces(r render.Renderer, ras *raster.Rasterizer) []byte {
	var out strings.Builder
	out.WriteString("# Blocks for tools/emulate.py. tools/assets writes this file.\n")
	seen := map[raster.Shape]bool{}
	add := func(name, svg string, w, h int) {
		ps, err := ras.Vectors(svg, 1)
		check(err)
		face := wire.Face{Width: uint16(w), Height: uint16(h)}
		for _, p := range ps {
			if !seen[p.Shape] {
				seen[p.Shape] = true
				fmt.Fprintf(&out, "shape %x\n", string(p.Shape))
			}
			face.Shapes = append(face.Shapes, wire.Placed{Shape: wire.IDOf([]byte(p.Shape)), X: int16(p.X), Y: int16(p.Y), Color: p.RGB565(), Alpha: p.Alpha})
		}
		fmt.Fprintf(&out, "%s %x\n", name, face.Bytes())
	}
	const size = theme.KeySize - 2*inset
	for _, f := range faces() {
		if !slices.Contains(unusedInTests, f.name) {
			add(f.name, r.Face(f.face, size), size, size)
		}
	}
	for _, s := range []string{"Sources", "Sky", "Trackpad", "Keyboard"} {
		add("title-"+strings.ToLower(s), player.TitleSVG(dim, s), view.BookWidth, view.TitleHeight)
	}
	add("pad", player.PadSVG(), view.BookWidth, view.BookHeight)
	for c := 'A'; c <= 'Z'; c++ {
		s := string(c)
		add("key-"+s, svg(rect(0, 0, 56, 56, 8, panel)+text(20, 38, 30, 600, word, s)), 56, 56)
	}
	return []byte(out.String())
}

// unusedInTests are states that no simulated case shows.
var unusedInTests = []string{"alloff-hold1", "alloff-hold2", "alloff-hold3", "alloff-hold4", "alloff-hold5", "alloff-hold6", "alloff-hold7"}

// vectors writes the faces as shapes, for the bench of the drawing, and
// prints what they cost on the way to the remote.
func vectors(file string, r render.Renderer, ras *raster.Rasterizer) {
	ids := map[raster.Shape]int{}
	var shapes []raster.Shape
	var places, list []byte
	u16 := func(b []byte, v int) []byte { return append(b, byte(v), byte(v>>8)) }
	perFace := map[int]int{}
	alone, aloneDeflated, svgDeflated := 0, 0, 0
	for _, f := range faces() {
		svg := r.Face(f.face, theme.KeySize-2*inset)
		ps, err := ras.Vectors(svg, 1)
		check(err)
		list = u16(list, len(ps))
		perFace[len(ps)]++
		var one []byte
		for _, p := range ps {
			id, ok := ids[p.Shape]
			if !ok {
				id = len(shapes)
				ids[p.Shape] = id
				shapes = append(shapes, p.Shape)
			}
			places = u16(u16(u16(u16(places, id), p.X+inset*raster.VectorUnit), p.Y+inset*raster.VectorUnit), int(p.RGB565()))
			places = append(places, p.Alpha, 0)
			one = append(append(one, p.Shape...), 1, 2, 3, 4, 5)
		}
		alone += len(one)
		aloneDeflated += deflated(one)
		svgDeflated += deflated([]byte(svg))
	}
	all := 0
	out := u16(u16(nil, len(shapes)), len(faces()))
	var bytes []byte
	for _, s := range shapes {
		out = u16(out, len(s))
		bytes = append(bytes, s...)
		all += len(s)
	}
	n := len(faces())
	fmt.Printf("%d faces, %d placed shapes, %d different shapes of %d bytes in all (%d deflated)\n", n, len(places)/10, len(shapes), all, deflated(bytes))
	fmt.Printf("one face alone: %d bytes, %d deflated; its SVG deflated %d\n", alone/n, aloneDeflated/n, svgDeflated/n)
	fmt.Println("shapes in a face -> faces:", perFace)
	out = append(append(append(out, list...), places...), bytes...)
	check(os.WriteFile(file, out, 0o644))
}

func deflated(b []byte) int {
	var n count
	w, err := flate.NewWriter(&n, 9)
	check(err)
	_, err = w.Write(b)
	check(err)
	check(w.Close())
	return int(n)
}

type count int

func (c *count) Write(b []byte) (int, error) { *c += count(len(b)); return len(b), nil }

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
