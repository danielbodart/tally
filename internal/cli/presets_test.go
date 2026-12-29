package cli

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

// presetGolden is testdata/render-presets: the files of `tally render`
// on examples/desk.json with each preset but native, one directory per
// preset. Native is testdata/render. sheet.png shows the deck of each
// preset side by side. Go writes them with -update.
var presetGolden = filepath.Join("..", "..", "testdata", "render-presets")

// presetAccents are the accents of the keys of the desk in the colours
// preset: the desk has none, so the files would show native.
var presetAccents = map[int]string{0: "#E04FB0", 1: "#14C8B4", 2: "#6B7BFF", 3: "#A66BFF"}

// presetConfig writes the desk config with a preset, and with the
// accents for colours. JSON objects lose their order, so the desk must
// be in key order already (nix-config writes it so), or the state order
// of the files changes. The test checks it.
func presetConfig(t *testing.T, preset string) string {
	t.Helper()
	data := readFile(t, example)
	var desk map[string]any
	if err := json.Unmarshal(data, &desk); err != nil {
		t.Fatal(err)
	}
	same, err := json.MarshalIndent(desk, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if string(same)+"\n" != string(data) {
		t.Fatal("examples/desk.json is not in key order: the preset files would change their order")
	}
	desk["theme"] = map[string]any{"preset": preset}
	if preset == "colours" {
		keys := desk["keys"].([]any)
		for i, c := range presetAccents {
			keys[i].(map[string]any)["accent"] = c
		}
	}
	out, err := json.Marshal(desk)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), preset+".json")
	if err := os.WriteFile(file, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// TestRenderPresets is G5 for the presets: `tally render` (no --faces)
// on the desk with the night and the colours presets, against
// testdata/render-presets/<preset>, by the same rules as
// TestRenderParity. To write the files again, run
// `go test ./internal/cli -run TestRenderPresets -update`. Look at the
// PNG files and sheet.png before you commit them.
func TestRenderPresets(t *testing.T) {
	r, _, err := drawing()
	if err != nil {
		t.Fatal(err)
	}
	decks := [][]byte{readFile(t, filepath.Join(renderGolden, "png", "deck.png"))}
	for _, preset := range []string{"night", "colours"} {
		dir := filepath.Join(presetGolden, preset)
		run := renderFile(t, r, presetConfig(t, preset), false)
		if *update {
			writePresetGolden(t, dir, run)
		}
		var want []string
		if err := json.Unmarshal(readFile(t, filepath.Join(dir, "files.json")), &want); err != nil {
			t.Fatalf("%s: %v (write it with -update)", preset, err)
		}
		if !slices.Equal(run.files, want) {
			t.Errorf("%s: files:\n%v\nwant:\n%v", preset, run.files, want)
		}
		var wg sync.WaitGroup
		for _, file := range run.files {
			name := strings.TrimSuffix(file, ".png")
			svg, err := os.ReadFile(filepath.Join(dir, "svg", name+".svg"))
			if err != nil {
				t.Errorf("%v (write it with -update)", err)
				continue
			}
			if got := run.svgs[file]; got != string(svg) {
				t.Errorf("%s %s: SVG differs\n got: %s\nwant: %s", preset, name, got, svg)
				continue
			}
			wg.Go(func() {
				d := golden.ComparePixels(golden.PNG(t, filepath.Join(dir, "png", file)), readPNG(t, filepath.Join(run.out, file)))
				if !d.Pass() {
					t.Errorf("%s %s: pixels do not match: %s", preset, name, d)
				}
			})
		}
		wg.Wait()
		decks = append(decks, readFile(t, filepath.Join(run.out, "deck.png")))
	}
	if *update {
		writeSheet(t, filepath.Join(presetGolden, "sheet.png"), decks)
	}
}

// writePresetGolden writes the file list, and the SVG and the PNG of
// each file, of one preset.
func writePresetGolden(t *testing.T, dir string, run renderRun) {
	t.Helper()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"svg", "png"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	list, err := json.MarshalIndent(run.files, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files.json"), append(list, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, file := range run.files {
		name := strings.TrimSuffix(file, ".png")
		if err := os.WriteFile(filepath.Join(dir, "svg", name+".svg"), []byte(run.svgs[file]), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "png", file), readFile(t, filepath.Join(run.out, file)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// writeSheet puts the deck images side by side, on black.
func writeSheet(t *testing.T, file string, decks [][]byte) {
	t.Helper()
	const gap = 24
	var imgs []image.Image
	w, h := gap, 0
	for _, d := range decks {
		img, err := png.Decode(bytes.NewReader(d))
		if err != nil {
			t.Fatal(err)
		}
		imgs = append(imgs, img)
		w += img.Bounds().Dx() + gap
		h = max(h, img.Bounds().Dy())
	}
	sheet := image.NewNRGBA(image.Rect(0, 0, w, h+2*gap))
	draw.Draw(sheet, sheet.Bounds(), image.Black, image.Point{}, draw.Src)
	x := gap
	for _, img := range imgs {
		b := img.Bounds()
		draw.Draw(sheet, image.Rect(x, gap, x+b.Dx(), gap+b.Dy()), img, b.Min, draw.Over)
		x += b.Dx() + gap
	}
	var out bytes.Buffer
	if err := png.Encode(&out, sheet); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
