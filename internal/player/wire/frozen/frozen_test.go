package frozen

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The examples are bytes that a remote with an old program sends and
// expects. If this test fails, the change is wrong, and not the file.
func TestExamples(t *testing.T) {
	text, err := os.ReadFile("testdata/messages.txt")
	if err != nil {
		t.Fatal(err)
	}
	examples := map[string][]byte{}
	for _, l := range strings.Split(strings.TrimSpace(string(text)), "\n")[1:] {
		name, data, _ := strings.Cut(l, " ")
		if examples[name], err = hex.DecodeString(data); err != nil {
			t.Fatal(err)
		}
	}
	for name, m := range map[string]Message{
		"have":  Have{State: Power, Runs: Sum{1, 2, 3, 4, 5, 6}, Refused: Sum{0x11, 0x12, 0x13, 0x14, 0x15, 0x16}},
		"offer": Offer{Size: 236_224, File: 104_582, Program: Sum{1, 2, 3, 4, 5, 6}},
		"need":  Need{First: 0x1234, Count: 4},
		"chunk": Chunk{Index: 0x1234, Bytes: []byte("0123456789ab")},
	} {
		if got := m.Encode(); !bytes.Equal(got, examples[name]) {
			t.Errorf("%s: % x, want % x", name, got, examples[name])
		}
		if got, err := Decode(examples[name]); err != nil || !reflect.DeepEqual(got, m) || !Is(examples[name]) {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, m)
		}
	}
	file := examples["file"]
	program, err := io.ReadAll(flate.NewReader(bytes.NewReader(file[32:])))
	if sum := sha256.Sum256(examples["program"]); err != nil || !bytes.Equal(program, examples["program"]) || !bytes.Equal(sum[:], file[:32]) {
		t.Errorf("the file gives %q, %v", program, err)
	}
}

// A frame that does not fit, and one of a later message.
func TestDecodeRefuses(t *testing.T) {
	for _, b := range [][]byte{nil, {typeHave}, {typeNeed, 1, 2}, {typeChunk, 1, 2}, make([]byte, 15), append([]byte{typeChunk}, make([]byte, 15)...), {0x4f, 1}} {
		if m, err := Decode(b); err == nil {
			t.Errorf("% x gives %+v", b, m)
		}
	}
	if !Is([]byte{0x4f}) || !Is([]byte{0xcf}) || Is([]byte{0x01}) || Is([]byte{0x84}) || Is(nil) {
		t.Error("the types of this package are 0x40 to 0x4f and 0xc0 to 0xcf")
	}
}
