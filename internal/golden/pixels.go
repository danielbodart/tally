package golden

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

// The pixel rule of the golden tests (docs/architecture.md, "Pixel rule (G3)").
// Two rasterisers give a little different anti-aliasing on the same
// shapes, so edges may differ a little. Flat areas must not.
const (
	// FlatMax is the largest channel difference on a flat pixel: one whose
	// 3 x 3 neighbourhood in the TS image has one colour.
	FlatMax = 2
	// EdgeMax is the largest channel difference on any other pixel.
	EdgeMax = 96
	// EdgeNear is a channel difference that most edge pixels stay within.
	EdgeNear = 32
	// EdgeNearShare is the share of edge pixels that must be within EdgeNear.
	EdgeNearShare = 0.995
	// MeanMax is the largest mean channel difference over the whole image.
	MeanMax = 1.0
)

// Diff tells how far an image is from its golden.
type Diff struct {
	Width, Height   int
	SizeOK          bool
	FlatPixels      int
	FlatWorst       int // largest channel difference on a flat pixel
	EdgePixels      int
	EdgeWorst       int     // largest channel difference on an edge pixel
	EdgeNearShare   float64 // share of edge pixels within EdgeNear
	MeanDifference  float64 // mean channel difference, all pixels and channels
	DifferentPixels int     // pixels with any channel difference
}

// Pass tells if the difference is within the parity rule.
func (d Diff) Pass() bool {
	return d.SizeOK && d.FlatWorst <= FlatMax && d.EdgeWorst <= EdgeMax &&
		d.EdgeNearShare >= EdgeNearShare && d.MeanDifference <= MeanMax
}

// Residual tells if a difference that misses the rule is still within the
// known residual of the stroked icons: the stroker of package raster is
// not Skia's, so a few edge pixels of curved strokes differ, and a flat
// pixel next to a stroke can differ by up to 32. The tests log such a
// case and fail only on a case that is worse. A change needs Dan's
// approval, as for the rule.
func (d Diff) Residual() bool {
	return d.SizeOK && d.FlatWorst <= 32 && d.EdgeWorst <= EdgeMax &&
		d.EdgeNearShare >= 0.98 && d.MeanDifference <= MeanMax
}

func (d Diff) String() string {
	if !d.SizeOK {
		return "the sizes differ"
	}
	return fmt.Sprintf("flat worst %d (max %d), edge worst %d (max %d), edge within %d: %.4f (min %.3f), mean %.3f (max %.1f), %d of %d pixels differ",
		d.FlatWorst, FlatMax, d.EdgeWorst, EdgeMax, EdgeNear, d.EdgeNearShare, EdgeNearShare, d.MeanDifference, MeanMax,
		d.DifferentPixels, d.Width*d.Height)
}

// ComparePixels compares an image with its golden (want) by the rule.
func ComparePixels(want, got *image.NRGBA) Diff {
	b := want.Bounds()
	d := Diff{Width: b.Dx(), Height: b.Dy(), SizeOK: got.Bounds().Size() == b.Size()}
	if !d.SizeOK {
		return d
	}
	gb := got.Bounds()
	total, near := 0, 0
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			wi := want.PixOffset(b.Min.X+x, b.Min.Y+y)
			gi := got.PixOffset(gb.Min.X+x, gb.Min.Y+y)
			worst := 0
			for c := 0; c < 4; c++ {
				diff := int(want.Pix[wi+c]) - int(got.Pix[gi+c])
				if diff < 0 {
					diff = -diff
				}
				total += diff
				worst = max(worst, diff)
			}
			if worst > 0 {
				d.DifferentPixels++
			}
			if flat(want, b.Min.X+x, b.Min.Y+y) {
				d.FlatPixels++
				d.FlatWorst = max(d.FlatWorst, worst)
			} else {
				d.EdgePixels++
				d.EdgeWorst = max(d.EdgeWorst, worst)
				if worst <= EdgeNear {
					near++
				}
			}
		}
	}
	d.MeanDifference = float64(total) / float64(4*b.Dx()*b.Dy())
	d.EdgeNearShare = 1
	if d.EdgePixels > 0 {
		d.EdgeNearShare = float64(near) / float64(d.EdgePixels)
	}
	return d
}

// flat tells if every pixel of the 3 x 3 neighbourhood (inside the image)
// has the colour of the pixel at x, y.
func flat(img *image.NRGBA, x, y int) bool {
	b := img.Bounds()
	c := img.PixOffset(x, y)
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			p := image.Pt(x+dx, y+dy)
			if !p.In(b) {
				continue
			}
			o := img.PixOffset(p.X, p.Y)
			if img.Pix[o] != img.Pix[c] || img.Pix[o+1] != img.Pix[c+1] || img.Pix[o+2] != img.Pix[c+2] || img.Pix[o+3] != img.Pix[c+3] {
				return false
			}
		}
	}
	return true
}

// PNG reads a golden PNG as straight RGBA.
func PNG(t testing.TB, path string) *image.NRGBA {
	t.Helper()
	n, err := ReadPNG(path)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// ReadPNG reads a PNG file as straight RGBA.
func ReadPNG(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if n, ok := img.(*image.NRGBA); ok {
		return n, nil
	}
	n := image.NewNRGBA(img.Bounds())
	draw.Draw(n, n.Bounds(), img, img.Bounds().Min, draw.Src)
	return n, nil
}
