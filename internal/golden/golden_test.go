package golden

import (
	"image/png"
	"os"
	"testing"
)

func TestEveryCaseHasItsFiles(t *testing.T) {
	cases := Cases(t)
	if len(cases) < 300 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		if SVG(t, c.Name) == "" {
			t.Errorf("%s: empty SVG", c.Name)
		}
		for scale, size := range c.Sizes {
			f, err := os.Open(PNGPath(c.Name, scale))
			if err != nil {
				t.Errorf("%s@%s: %v", c.Name, scale, err)
				continue
			}
			cfg, err := png.DecodeConfig(f)
			f.Close()
			if err != nil || cfg.Width != size[0] || cfg.Height != size[1] {
				t.Errorf("%s@%s: %v %dx%d, want %v", c.Name, scale, err, cfg.Width, cfg.Height, size)
			}
		}
		if c.JPEG {
			if _, err := os.Stat(JPEGPath(c.Name)); err != nil {
				t.Errorf("%s: %v", c.Name, err)
			}
		}
	}
}

func TestGzipFilesRead(t *testing.T) {
	var widths []map[string]any
	JSON(t, "widths.json", &widths)
	if len(widths) < 1000 {
		t.Fatalf("only %d widths", len(widths))
	}
}
