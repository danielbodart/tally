// Package jsonx is the JSON reader of the config, and the helpers that
// check a part of it. It gives the values that JavaScript's JSON.parse
// gives, with the key order of a JavaScript object:
//
//   - null is nil, true and false are bool, a number is float64 (1e400
//     is +Inf, as in JavaScript), a string is string, a list is []any and
//     an object is *Object.
//   - An object keeps its keys in the order of a JavaScript object: the
//     array index keys ("0", "1", ...) first, in number order, then the
//     other keys in the order of the text. A key that is twice in the
//     text keeps its first place and its last value.
//   - A missing field is the value Undefined{}, not nil.
//
// One difference: JSON.parse keeps a "__proto__" key, but the TS then
// lost it when it copied the states. This reader keeps it, and so does
// the rest of the port.
//
// A check helper stops at the first mistake with Fail. Catch, in a
// defer, turns that mistake into an *Error.
package jsonx

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Undefined is the value of a field that is not there.
type Undefined struct{}

// Defined tells if v is a value, not a missing field. A JSON null is a
// value.
func Defined(v any) bool { return v != any(Undefined{}) }

// Object is a JSON object with its keys in JavaScript order.
type Object struct {
	keys   []string
	values map[string]any
}

// NewObject gives an empty object.
func NewObject() *Object { return &Object{values: map[string]any{}} }

// Get gives the value of a key, or Undefined{}.
func (o *Object) Get(k string) any {
	if v, ok := o.values[k]; ok {
		return v
	}
	return Undefined{}
}

// Has tells if the object has the key.
func (o *Object) Has(k string) bool {
	_, ok := o.values[k]
	return ok
}

// Set gives a key a value. A new key goes at the end.
func (o *Object) Set(k string, v any) {
	if _, ok := o.values[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.values[k] = v
}

// Keys gives a copy of the keys, in order.
func (o *Object) Keys() []string { return append([]string(nil), o.keys...) }

// Len gives the number of keys.
func (o *Object) Len() int { return len(o.keys) }

// order puts the array index keys first, in number order, as a
// JavaScript object does.
func (o *Object) order() {
	var index []string
	var rest []string
	for _, k := range o.keys {
		if isArrayIndex(k) {
			index = append(index, k)
		} else {
			rest = append(rest, k)
		}
	}
	if len(index) == 0 {
		return
	}
	// Insertion sort by value: the lists are short.
	for i := 1; i < len(index); i++ {
		for j := i; j > 0 && indexValue(index[j]) < indexValue(index[j-1]); j-- {
			index[j], index[j-1] = index[j-1], index[j]
		}
	}
	o.keys = append(index, rest...)
}

// isArrayIndex tells a canonical number from 0 to 2^32 - 2, as "7" (not
// "07" or "-1").
func isArrayIndex(k string) bool {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < '0' || k[i] > '9' {
			return false
		}
	}
	return indexValue(k) <= math.MaxUint32-1
}

func indexValue(k string) uint64 {
	v, _ := strconv.ParseUint(k, 10, 64)
	return v
}

// Parse reads one JSON value, with only white space round it.
func Parse(text string) (any, error) {
	p := &parser{s: text}
	p.space()
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i < len(p.s) {
		return nil, p.errorf("unexpected %s after the value", p.what())
	}
	return v, nil
}

// maxDepth stops a deep nest of lists before it fills the stack.
const maxDepth = 10000

type parser struct {
	s string
	i int
}

func (p *parser) errorf(format string, a ...any) error {
	line, col := 1, 1
	for _, r := range p.s[:p.i] {
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return fmt.Errorf("%s at line %d, column %d", fmt.Sprintf(format, a...), line, col)
}

// what names the text at the read position, for an error.
func (p *parser) what() string {
	if p.i >= len(p.s) {
		return "end of the text"
	}
	r, _ := utf8.DecodeRuneInString(p.s[p.i:])
	return strconv.QuoteRune(r)
}

func (p *parser) space() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, p.errorf("too deep")
	}
	if p.i >= len(p.s) {
		return nil, p.errorf("unexpected end of the text")
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.object(depth)
	case c == '[':
		return p.list(depth)
	case c == '"':
		return p.str()
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	case strings.HasPrefix(p.s[p.i:], "true"):
		p.i += 4
		return true, nil
	case strings.HasPrefix(p.s[p.i:], "false"):
		p.i += 5
		return false, nil
	case strings.HasPrefix(p.s[p.i:], "null"):
		p.i += 4
		return nil, nil
	}
	return nil, p.errorf("unexpected %s", p.what())
}

func (p *parser) object(depth int) (any, error) {
	p.i++ // {
	o := NewObject()
	p.space()
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		return o, nil
	}
	for {
		p.space()
		if p.i >= len(p.s) || p.s[p.i] != '"' {
			if p.i >= len(p.s) {
				return nil, p.errorf("unexpected end of the text")
			}
			return nil, p.errorf("a property name must be a string, not %s", p.what())
		}
		k, err := p.str()
		if err != nil {
			return nil, err
		}
		p.space()
		if p.i >= len(p.s) || p.s[p.i] != ':' {
			return nil, p.errorf("expected ':' after a property name, not %s", p.what())
		}
		p.i++
		p.space()
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		o.Set(k.(string), v)
		p.space()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			o.order()
			return o, nil
		}
		return nil, p.errorf("expected ',' or '}', not %s", p.what())
	}
}

func (p *parser) list(depth int) (any, error) {
	p.i++ // [
	out := []any{}
	p.space()
	if p.i < len(p.s) && p.s[p.i] == ']' {
		p.i++
		return out, nil
	}
	for {
		p.space()
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		p.space()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.s) && p.s[p.i] == ']' {
			p.i++
			return out, nil
		}
		return nil, p.errorf("expected ',' or ']', not %s", p.what())
	}
}

func (p *parser) number() (any, error) {
	start := p.i
	digits := func() int {
		n := 0
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			n++
		}
		return n
	}
	if p.s[p.i] == '-' {
		p.i++
	}
	if p.i < len(p.s) && p.s[p.i] == '0' {
		p.i++
	} else if digits() == 0 {
		return nil, p.errorf("a number needs a digit")
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		if digits() == 0 {
			return nil, p.errorf("a number needs a digit after the point")
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if digits() == 0 {
			return nil, p.errorf("a number needs a digit in the exponent")
		}
	}
	// ParseFloat rounds as JavaScript does; out of range it gives ±Inf
	// or 0, which is also what JavaScript gives.
	v, _ := strconv.ParseFloat(p.s[start:p.i], 64)
	return v, nil
}

func (p *parser) str() (any, error) {
	p.i++ // "
	var b strings.Builder
	for {
		if p.i >= len(p.s) {
			return nil, p.errorf("unexpected end of the text in a string")
		}
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			return b.String(), nil
		case c < 0x20:
			return nil, p.errorf("a control character in a string")
		case c == '\\':
			p.i++
			if p.i >= len(p.s) {
				return nil, p.errorf("unexpected end of the text in a string")
			}
			e := p.s[p.i]
			p.i++
			switch e {
			case '"', '\\', '/':
				b.WriteByte(e)
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				r, err := p.hex4()
				if err != nil {
					return nil, err
				}
				if utf16.IsSurrogate(r) && r < 0xDC00 && strings.HasPrefix(p.s[p.i:], `\u`) {
					save := p.i
					p.i += 2
					r2, err := p.hex4()
					if err == nil && r2 >= 0xDC00 && r2 <= 0xDFFF {
						r = utf16.DecodeRune(r, r2)
					} else {
						p.i = save
					}
				}
				// A lone surrogate cannot be in a Go string: it becomes U+FFFD.
				b.WriteRune(r)
			default:
				p.i--
				return nil, p.errorf("a bad escape \\%s in a string", p.what())
			}
		default:
			r, size := utf8.DecodeRuneInString(p.s[p.i:])
			b.WriteRune(r)
			p.i += size
		}
	}
}

func (p *parser) hex4() (rune, error) {
	if p.i+4 > len(p.s) {
		return 0, p.errorf("a \\u escape needs four hex digits")
	}
	v, err := strconv.ParseUint(p.s[p.i:p.i+4], 16, 32)
	if err != nil || strings.ContainsAny(p.s[p.i:p.i+4], "+-") {
		return 0, p.errorf("a \\u escape needs four hex digits")
	}
	p.i += 4
	return rune(v), nil
}
