package jsfmt

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// DecodeText turns bytes into text as the WHATWG UTF-8 decoder does, as
// Bun's file.text() and Response.text() do: a UTF-8 byte order mark at the
// start goes, and each bad UTF-8 sequence becomes U+FFFD.
func DecodeText(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size <= 1 {
			b.WriteRune(utf8.RuneError)
			data = data[badPrefix(data):]
			continue
		}
		b.WriteRune(r)
		data = data[size:]
	}
	return b.String()
}

// badPrefix gives the length of the maximal bad part at the start of
// data, as the WHATWG UTF-8 decoder takes it: a lead byte with the
// continuation bytes that may follow it, up to the first that may not.
func badPrefix(data []byte) int {
	c := data[0]
	var need int
	lo, hi := byte(0x80), byte(0xBF)
	switch {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c >= 0xE0 && c <= 0xEF:
		need = 2
		if c == 0xE0 {
			lo = 0xA0
		} else if c == 0xED {
			hi = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		need = 3
		if c == 0xF0 {
			lo = 0x90
		} else if c == 0xF4 {
			hi = 0x8F
		}
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(data) {
		b := data[n]
		if b < lo || b > hi {
			break
		}
		lo, hi = 0x80, 0xBF
		n++
	}
	return n
}
