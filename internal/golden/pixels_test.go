package golden

import (
	"image"
	"testing"
)

func TestAGoldenEqualsItself(t *testing.T) {
	for _, c := range []string{"keys/area-dan", "panels/now-playing", "docs/deck"} {
		img := PNG(t, PNGPath(c, "1"))
		if d := ComparePixels(img, img); !d.Pass() || d.DifferentPixels != 0 {
			t.Errorf("%s: %v", c, d)
		}
	}
}

func TestAOnePixelShiftFails(t *testing.T) {
	want := PNG(t, PNGPath("keys/area-dan", "1"))
	got := image.NewNRGBA(want.Bounds())
	b := want.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			src := min(x+1, b.Dx()-1)
			copy(got.Pix[got.PixOffset(x, y):got.PixOffset(x, y)+4], want.Pix[want.PixOffset(src, y):want.PixOffset(src, y)+4])
		}
	}
	if d := ComparePixels(want, got); d.Pass() {
		t.Errorf("a shift passes: %v", d)
	}
}

func TestAColourChangeOnAFlatAreaFails(t *testing.T) {
	want := PNG(t, PNGPath("keys/area-dan", "1"))
	got := image.NewNRGBA(want.Bounds())
	copy(got.Pix, want.Pix)
	o := got.PixOffset(60, 110) // the green background, far from text
	got.Pix[o+1] -= 3
	if d := ComparePixels(want, got); d.Pass() {
		t.Errorf("a colour change passes: %v", d)
	}
}

func TestSmallEdgeDifferencesPass(t *testing.T) {
	want := PNG(t, PNGPath("keys/area-dan", "1"))
	got := image.NewNRGBA(want.Bounds())
	copy(got.Pix, want.Pix)
	b := want.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			if !flat(want, x, y) {
				o := got.PixOffset(x, y)
				if got.Pix[o] > 10 {
					got.Pix[o] -= 10
				} else {
					got.Pix[o] += 10
				}
			}
		}
	}
	if d := ComparePixels(want, got); !d.Pass() {
		t.Errorf("anti-aliasing noise fails: %v", d)
	}
}
