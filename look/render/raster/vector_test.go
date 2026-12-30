package raster

import "testing"

func TestVectorsKeepOneShapeForOneLetter(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	const open = `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="40" viewBox="0 0 100 40">`
	ps, err := r.Vectors(open+`<text x="5" y="30" font-family="Barlow Condensed" font-size="20" font-weight="600" fill="#FF0000">AIA</text></svg>`, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 {
		t.Fatalf("%d shapes, want 3", len(ps))
	}
	same := map[Shape]int{}
	for _, p := range ps {
		same[p.Shape]++
		if p.R != 255 || p.G != 0 || p.Alpha != 255 {
			t.Errorf("colour %d %d %d, alpha %d", p.R, p.G, p.B, p.Alpha)
		}
	}
	if len(same) != 2 {
		t.Errorf("%d different shapes, want 2", len(same))
	}

	// The outline of a line is small: strokePath gives some thousand bytes.
	ps, err = r.Vectors(open+`<rect x="2" y="2" width="90" height="30" rx="8" fill="none" stroke="#FFFFFF" stroke-width="4"/></svg>`, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || len(ps[0].Shape) > 200 || ps[0].X != 0 || ps[0].Y != 0 {
		t.Errorf("the line is %d shapes, the first of %d bytes at %d %d", len(ps), len(ps[0].Shape), ps[0].X, ps[0].Y)
	}
}
