package jsfmt

import "testing"

func TestDecodeText(t *testing.T) {
	cases := map[string]string{
		"plain":                 "plain",
		"\uFEFFbom":             "bom",
		"a\uFEFF":               "a\uFEFF",
		"\xe2\x82":              "\uFFFD",
		"\xe2\x82x":             "\uFFFDx",
		"\xff\xfe":              "\uFFFD\uFFFD",
		"\xed\xa0\x80":          "\uFFFD\uFFFD\uFFFD",
		"\xf0\x9f\x98":          "\uFFFD",
		"\xf0\x9f\x98\x80 ok":   "\U0001F600 ok",
		"\xc0\xaf":              "\uFFFD\uFFFD",
		"\xf4\x90\x80\x80":      "\uFFFD\uFFFD\uFFFD\uFFFD",
		"\xe0\x80\x80":          "\uFFFD\uFFFD\uFFFD",
		"x\xf0\x9f\x98\xf0\x9f": "x\uFFFD\uFFFD",
	}
	for in, want := range cases {
		if got := DecodeText([]byte(in)); got != want {
			t.Errorf("DecodeText(%q) = %q, want %q", in, got, want)
		}
	}
}
