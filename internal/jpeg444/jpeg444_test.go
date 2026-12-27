package jpeg444

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"

	"github.com/danielbodart/tally/internal/golden"
)

// sampling gives the sampling factors of the components in the SOF0 of a JPEG.
func sampling(t *testing.T, data []byte) []byte {
	t.Helper()
	for i := 2; i+4 < len(data); {
		if data[i] != 0xff {
			t.Fatal("bad marker")
		}
		m, n := data[i+1], int(data[i+2])<<8|int(data[i+3])
		if m == sof0Marker {
			s := data[i+4:]
			var f []byte
			for c := 0; c < int(s[5]); c++ {
				f = append(f, s[7+3*c])
			}
			return f
		}
		i += 2 + n
	}
	t.Fatal("no SOF0")
	return nil
}

// scan gives the entropy-coded data of a JPEG: the bytes after SOS.
func scan(t *testing.T, data []byte) []byte {
	t.Helper()
	i := bytes.Index(data, []byte{0xff, 0xda})
	if i < 0 {
		t.Fatal("no SOS")
	}
	return data[i:]
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// G4: each scale-1 golden PNG that the deck got as a JPEG.
func TestJPEGIsTheTS(t *testing.T) {
	n, worst, scanDiffer := 0, 0, 0
	for _, c := range golden.Cases(t) {
		if !c.JPEG {
			continue
		}
		n++
		src := golden.PNG(t, golden.PNGPath(c.Name, "1"))
		var out bytes.Buffer
		if err := Encode(&out, src); err != nil {
			t.Fatal(err)
		}
		if s := sampling(t, out.Bytes()); !bytes.Equal(s, []byte{0x11, 0x11, 0x11}) {
			t.Fatalf("%s: sampling %x", c.Name, s)
		}
		want, err := os.ReadFile(golden.JPEGPath(c.Name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want, out.Bytes()) {
			t.Errorf("%s: the bytes are not the TS's", c.Name)
			if !bytes.Equal(scan(t, want), scan(t, out.Bytes())) {
				scanDiffer++
			}
		}
		a, b := decode(t, want), decode(t, out.Bytes())
		if a.Bounds() != b.Bounds() {
			t.Fatalf("%s: size %v, want %v", c.Name, b.Bounds(), a.Bounds())
		}
		cw := 0
		for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
			for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
				p := color.NRGBAModel.Convert(a.At(x, y)).(color.NRGBA)
				q := color.NRGBAModel.Convert(b.At(x, y)).(color.NRGBA)
				for _, d := range []int{int(p.R) - int(q.R), int(p.G) - int(q.G), int(p.B) - int(q.B)} {
					cw = max(cw, d, -d)
				}
			}
		}
		worst = max(worst, cw)
		if cw > 3 {
			t.Errorf("%s: a channel differs by %d", c.Name, cw)
		}
	}
	t.Logf("%d JPEGs, the largest channel difference is %d, %d scans are not byte for byte the TS's", n, worst, scanDiffer)
}

func TestTheGoldenJPEGsAre444(t *testing.T) {
	data, err := os.ReadFile(golden.JPEGPath("keys/blank"))
	if err != nil {
		t.Fatal(err)
	}
	if s := sampling(t, data); !bytes.Equal(s, []byte{0x11, 0x11, 0x11}) {
		t.Errorf("sampling %x", s)
	}
}

func TestAlphaIsIgnored(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{200, 40, 10, 0})
	}
	var out bytes.Buffer
	if err := Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decode(t, out.Bytes()).At(3, 3).RGBA()
	if d := int(r>>8) - 200; d > 2 || d < -2 || g>>8 > 42 || b>>8 > 12 {
		t.Errorf("got %d %d %d", r>>8, g>>8, b>>8)
	}
}
