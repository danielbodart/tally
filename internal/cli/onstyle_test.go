package cli

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
	"github.com/danielbodart/tally/internal/theme"
)

// onSheet is the contact sheet of the on styles: Dan's desk with the
// night preset, one row for each on style and ink. Go writes it with
// -update, at the real key size and at 2x.
var onSheet = filepath.Join(presetGolden, "night-on")

// onSamples are the faces of the sheet: the file and its caption.
var onSamples = []struct{ file, caption string }{
	{"key-3-live.png", "Live"},
	{"key-3-ready.png", "On"},
	{"key-3-starting.png", "Idle"},
	{"key-3-off.png", "Dim"},
	{"key-3-failed.png", "Failed"},
	{"key-1-speakers-live.png", "Active"},
	{"key-0-live.png", "Mic live"},
}

// onRow is one row of the sheet.
type onRow struct{ caption, style, ink string }

func onRows() []onRow {
	rows := []onRow{{"Today: tone", theme.OnTone, ""}}
	letters := "abcd"
	for i, s := range theme.OnStyles()[1:] {
		rows = append(rows, onRow{"(" + letters[i:i+1] + ") " + s, s, theme.OnInkLit})
	}
	for i, s := range theme.OnStyles()[1:] {
		rows = append(rows, onRow{"(" + letters[i:i+1] + ") " + s + ", idle ink", s, theme.OnInkIdle})
	}
	return rows
}

// TestNightOnStyles draws the on styles of the night preset side by
// side, so Dan can pick one. Each row shows the on key with a lit key,
// an idle key, a dim key and the FAILED border. To write the sheet
// again, run `go test ./internal/cli -run TestNightOnStyles -update`.
// Look at night-on.png before you commit it.
func TestNightOnStyles(t *testing.T) {
	r, rs, err := drawing()
	if err != nil {
		t.Fatal(err)
	}
	const (
		key     = 120
		gap     = 12
		left    = 230
		top     = 40
		caption = 16.0
	)
	rows := onRows()
	width := left + len(onSamples)*(key+gap)
	height := top + len(rows)*(key+gap)
	var b strings.Builder
	text := func(x, y float64, s string, size float64, color string) {
		b.WriteString(`<text x="` + strconv.FormatFloat(x, 'f', -1, 64) + `" y="` + strconv.FormatFloat(y, 'f', -1, 64) +
			`" font-family="` + theme.FontFamily + `" font-size="` + strconv.FormatFloat(size, 'f', -1, 64) +
			`" font-weight="600" fill="` + color + `">` + s + `</text>`)
	}
	b.WriteString(`<rect width="` + itoa(width) + `" height="` + itoa(height) + `" fill="#000000"/>`)
	for i, s := range onSamples {
		text(float64(left+i*(key+gap)+8), top-14, strings.ToUpper(s.caption), caption, "#A5A8AE")
	}
	for j, row := range rows {
		th := map[string]any{"preset": "night", "key": map[string]any{"onStyle": row.style}}
		if row.ink != "" {
			th["key"].(map[string]any)["onInk"] = row.ink
		}
		run := renderFile(t, r, themeConfig(t, "night-"+row.style+"-"+row.ink, th), false)
		y := top + j*(key+gap)
		text(12, float64(y+key/2+6), row.caption, 20, "#F4F4F5")
		for i, s := range onSamples {
			face, ok := run.svgs[s.file]
			if !ok {
				t.Fatalf("no %s", s.file)
			}
			b.WriteString(`<svg x="` + itoa(left+i*(key+gap)) + `" y="` + itoa(y) + `" width="` + itoa(key) + `" height="` + itoa(key) +
				`" viewBox="0 0 ` + itoa(key) + ` ` + itoa(key) + `">` + inner(face) + `</svg>`)
		}
	}
	sheet := `<svg xmlns="http://www.w3.org/2000/svg" width="` + itoa(width) + `" height="` + itoa(height) +
		`" viewBox="0 0 ` + itoa(width) + ` ` + itoa(height) + `">` + b.String() + `</svg>`
	for _, scale := range []float64{1, 2} {
		img, err := rs.Rasterize(sheet, scale)
		if err != nil {
			t.Fatal(err)
		}
		file := onSheet + ".png"
		if scale == 2 {
			file = onSheet + "@2x.png"
		}
		if *update {
			var out bytes.Buffer
			if err := png.Encode(&out, img); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if d := golden.ComparePixels(golden.PNG(t, file), img); !d.Pass() {
			t.Errorf("%s: pixels do not match: %s", filepath.Base(file), d)
		}
	}
}

// inner strips the outer <svg ...> and </svg> of a face.
func inner(s string) string {
	if i := strings.IndexByte(s, '>'); strings.HasPrefix(s, "<svg") && i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSuffix(s, "</svg>")
}
