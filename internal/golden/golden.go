// Package golden reads the files in testdata/golden. They were recorded
// from the TypeScript tally at commit fd54979 and are now fixed fixtures.
// Only tests use this package. Go never writes these files.
package golden

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Dir gives the absolute path of testdata/golden.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "golden")
}

// Path gives the absolute path of a golden file.
func Path(name string) string { return filepath.Join(Dir(), filepath.FromSlash(name)) }

// Read gives the bytes of a golden file. A name that ends in .json also
// finds the file name.json.gz, and gives its uncompressed bytes.
func Read(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(Path(name))
	if os.IsNotExist(err) {
		data, err = os.ReadFile(Path(name + ".gz"))
		if err == nil {
			data, err = gunzip(data)
		}
	}
	if err != nil {
		t.Fatalf("golden %s: %v", name, err)
	}
	return data
}

// JSON decodes a golden JSON file into v.
func JSON(t testing.TB, name string, v any) {
	t.Helper()
	if err := json.Unmarshal(Read(t, name), v); err != nil {
		t.Fatalf("golden %s: %v", name, err)
	}
}

// Case is one render case of cases.json.
type Case struct {
	Name  string            `json:"name"`
	What  string            `json:"what"`
	Sizes map[string][2]int `json:"sizes"`
	JPEG  bool              `json:"jpeg"`
}

// Cases gives every render case.
func Cases(t testing.TB) []Case {
	t.Helper()
	var cs []Case
	JSON(t, "cases.json", &cs)
	return cs
}

// SVG gives the SVG text of a render case.
func SVG(t testing.TB, c string) string { return string(Read(t, "svg/"+c+".svg")) }

// PNGPath gives the path of a case's straight RGBA pixels at a scale, as
// "1", "2", "1.5" or "4".
func PNGPath(c, scale string) string { return Path("png/" + c + "@" + scale + ".png") }

// JPEGPath gives the path of the JPEG bytes the TS sent to the deck for a case.
func JPEGPath(c string) string { return Path("jpeg/" + c + ".jpg") }

func gunzip(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
