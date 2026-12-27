// Package jsfmt copies the JavaScript number and string rules that the
// TypeScript tally used, so the Go port writes the same text: SVG
// attributes, turn amounts, log lines and messages.
package jsfmt

import (
	"math"
	"strconv"
	"strings"
)

// Round is JavaScript's Math.round: the nearest integer, and a half goes
// up (toward +Inf). Go's math.Round takes a negative half away from zero,
// so -2.5 gives -3 there and -2 here. A value in [-0.5, 0) gives -0.
func Round(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v == 0 {
		return v
	}
	if v < 0 && v >= -0.5 {
		return math.Copysign(0, -1)
	}
	if math.Abs(v) >= 1<<52 {
		return v // already an integer
	}
	r := math.Floor(v)
	if v-r >= 0.5 {
		r++
	}
	return r
}

// RoundTo rounds v to a fixed step as the TS did with
// Math.round(v * scale) / scale: RoundTo(v, 100) keeps two decimals.
func RoundTo(v, scale float64) float64 { return Round(v*scale) / scale }

// N is the TS n(): a number for an SVG attribute, with two decimals at
// most and no trailing zeros, as String(Math.round(v * 100) / 100).
func N(v float64) string { return String(RoundTo(v, 100)) }

// String is JavaScript's String(number): the shortest text that reads
// back as the same float64, in decimal from 1e-7 to 1e21 and in
// exponent form outside it ("1e+21", "1.5e-7"). -0 gives "0".
func String(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Infinity"
	case math.IsInf(v, -1):
		return "-Infinity"
	case v == 0:
		return "0"
	}
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	// Shortest digits, as d.ddde±x.
	e := strconv.FormatFloat(v, 'e', -1, 64)
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	k := len(digits)
	n := x + 1 // the position of the decimal point, as in ECMA-262 Number::toString
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	out := digits[:1]
	if k > 1 {
		out += "." + digits[1:]
	}
	if n-1 >= 0 {
		return sign + out + "e+" + strconv.Itoa(n-1)
	}
	return sign + out + "e-" + strconv.Itoa(1-n)
}

// IsSpace tells the characters that JavaScript's String.prototype.trim,
// Number(string) and the regular expression \s take as white space or
// line ends.
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// Trim is JavaScript's String.prototype.trim.
func Trim(s string) string { return strings.TrimFunc(s, IsSpace) }

// TrimEnd is JavaScript's String.prototype.trimEnd.
func TrimEnd(s string) string { return strings.TrimRightFunc(s, IsSpace) }

// Number is JavaScript's Number(string). White space round the text is
// dropped; empty text gives 0. It reads decimals ("3", "-3.5", ".5",
// "3.", "1e3"), "Infinity" with a sign, and 0x, 0o and 0b integers
// without a sign. Anything else gives NaN.
func Number(s string) float64 {
	s = Trim(s)
	if s == "" {
		return 0
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			return radix(s[2:], base)
		}
	}
	if !isDecimal(s) {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !math.IsInf(v, 0) {
		return math.NaN()
	}
	return v
}

// radix reads digits in a base, as a float64, for any length.
func radix(digits string, base int) float64 {
	v := 0.0
	for _, c := range digits {
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'z':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = int(c-'A') + 10
		default:
			return math.NaN()
		}
		if d >= base {
			return math.NaN()
		}
		v = v*float64(base) + float64(d)
	}
	if digits == "" {
		return math.NaN()
	}
	return v
}

// isDecimal tells a StrDecimalLiteral: [+-] digits [. digits] [e [+-] digits],
// with digits on at least one side of the point.
func isDecimal(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	before := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		before++
	}
	after := 0
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			after++
		}
	}
	if before+after == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		exp := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			exp++
		}
		if exp == 0 {
			return false
		}
	}
	return i == len(s)
}
