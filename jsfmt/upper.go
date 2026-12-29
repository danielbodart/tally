package jsfmt

import (
	"strings"
	"unicode"
)

// Upper is JavaScript's String.prototype.toUpperCase: the full Unicode
// mapping with no locale, so "ß" gives "SS". Go's strings.ToUpper keeps
// "ß" and maps one code point to one.
func Upper(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if to, ok := upperSpecial[r]; ok {
			b.WriteString(to)
			continue
		}
		if upperKeep[r] {
			b.WriteRune(r)
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}
