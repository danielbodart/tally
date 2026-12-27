package raster

import (
	"image"
	stdcolor "image/color"
	"image/png"
	"os"
	"strconv"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

// TestZoom writes a zoomed TS | Go | diff of one case (env ZOOM_CASE, ZOOM_SCALE).
func TestZoom(t *testing.T) {
	name := os.Getenv("ZOOM_CASE")
	if name == "" {
		t.Skip()
	}
	s := os.Getenv("ZOOM_SCALE")
	if s == "" {
		s = "1"
	}
	z, _ := strconv.Atoi(os.Getenv("ZOOM"))
	if z == 0 {
		z = 4
	}
	r, _ := New()
	sc, _ := strconv.ParseFloat(s, 64)
	got, err := r.Rasterize(golden.SVG(t, name), sc)
	if err != nil {
		t.Fatal(err)
	}
	want := golden.PNG(t, golden.PNGPath(name, s))
	t.Log(golden.ComparePixels(want, got))
	b := want.Bounds()
	x0, y0, x1, y1 := 0, 0, b.Dx(), b.Dy()
	if v := os.Getenv("ZOOM_RECT"); v != "" {
		var a [4]int
		for i, p := range splitInts(v) {
			a[i] = p
		}
		x0, y0, x1, y1 = a[0], a[1], a[2], a[3]
	}
	w, h := x1-x0, y1-y0
	pos, neg := 0, 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			d := int(want.NRGBAAt(x, y).R) - int(got.NRGBAAt(x, y).R)
			if d > 0 {
				pos += d
			} else {
				neg -= d
			}
		}
	}
	t.Logf("want brighter by %d, got brighter by %d", pos, neg)
	out := image.NewNRGBA(image.Rect(0, 0, (3*w+2)*z, h*z))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := want.NRGBAAt(x0+x, y0+y)
			g := got.NRGBAAt(x0+x, y0+y)
			d := 0
			for _, p := range [][2]uint8{{a.R, g.R}, {a.G, g.G}, {a.B, g.B}, {a.A, g.A}} {
				v := int(p[0]) - int(p[1])
				d = max(d, v, -v)
			}
			dc := stdcolor.NRGBA{uint8(min(255, d*4)), 0, 0, 255}
			if d > 0 && d < 3 {
				dc = stdcolor.NRGBA{0, 120, 0, 255}
			}
			for dy := 0; dy < z; dy++ {
				for dx := 0; dx < z; dx++ {
					out.SetNRGBA(x*z+dx, y*z+dy, a)
					out.SetNRGBA((w+1+x)*z+dx, y*z+dy, g)
					out.SetNRGBA((2*w+2+x)*z+dx, y*z+dy, dc)
				}
			}
		}
	}
	f, _ := os.Create(os.Getenv("ZOOM_OUT"))
	defer f.Close()
	png.Encode(f, out)
}

func splitInts(s string) []int {
	var out []int
	n, neg, in := 0, false, false
	for _, c := range s + "," {
		switch {
		case c == '-':
			neg = true
		case c >= '0' && c <= '9':
			n = n*10 + int(c-'0')
			in = true
		default:
			if in {
				if neg {
					n = -n
				}
				out = append(out, n)
			}
			n, neg, in = 0, false, false
		}
	}
	return out
}

func TestWorstFlat(t *testing.T) {
	name := os.Getenv("FLAT_CASE")
	if name == "" {
		t.Skip()
	}
	s := os.Getenv("ZOOM_SCALE")
	r, _ := New()
	sc, _ := strconv.ParseFloat(s, 64)
	got, _ := r.Rasterize(golden.SVG(t, name), sc)
	want := golden.PNG(t, golden.PNGPath(name, s))
	b := want.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := want.NRGBAAt(x, y)
			flat := true
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if image.Pt(x+dx, y+dy).In(b) && want.NRGBAAt(x+dx, y+dy) != c {
						flat = false
					}
				}
			}
			g := got.NRGBAAt(x, y)
			if flat && (absd(c.R, g.R) > 2 || absd(c.G, g.G) > 2 || absd(c.B, g.B) > 2 || absd(c.A, g.A) > 2) {
				t.Logf("%d,%d want %v got %v", x, y, c, g)
			}
		}
	}
}

func absd(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
