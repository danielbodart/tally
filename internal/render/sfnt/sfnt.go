// Package sfnt reads the parts of a TrueType font that tally needs: the
// character map, the advance widths, the GPOS pair kerning and the glyph
// outlines. It uses the standard library only, and it reads the tables
// as opentype.js 2.0.2 and ttf-parser read them, so that widths and
// shapes are the same as in the TypeScript tally.
//
// It reads trusted, embedded fonts. It checks bounds, so a bad font gives
// an error or an empty glyph, not a panic.
package sfnt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// Font is a parsed TrueType font. It is read-only and safe for use by
// many goroutines.
type Font struct {
	data       []byte
	unitsPerEm uint16
	numGlyphs  int
	advances   []uint16 // one per glyph
	cmap       map[rune]uint16
	kern       []pairSubtable
	glyf, loca []byte
	longLoca   bool
	ascender   int16
	descender  int16
	gsub, gpos int // table offsets in data, or -1
}

type pairSubtable struct {
	// off is the subtable's offset in data.
	off int
}

func u16(b []byte, o int) uint16 {
	if o < 0 || o+2 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint16(b[o:])
}

func i16(b []byte, o int) int16 { return int16(u16(b, o)) }

func u32(b []byte, o int) uint32 {
	if o < 0 || o+4 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint32(b[o:])
}

// Parse reads a TrueType font file.
func Parse(data []byte) (*Font, error) {
	if len(data) < 12 {
		return nil, errors.New("sfnt: too short")
	}
	if v := u32(data, 0); v != 0x00010000 && v != 0x74727565 {
		return nil, errors.New("sfnt: not a TrueType font")
	}
	tables := map[string][]byte{}
	offsets := map[string]int{}
	n := int(u16(data, 4))
	for i := 0; i < n; i++ {
		r := 12 + 16*i
		if r+16 > len(data) {
			return nil, errors.New("sfnt: bad table directory")
		}
		tag := string(data[r : r+4])
		off, length := int(u32(data, r+8)), int(u32(data, r+12))
		if off < 0 || length < 0 || off+length > len(data) {
			return nil, fmt.Errorf("sfnt: table %q out of bounds", tag)
		}
		tables[tag] = data[off : off+length]
		offsets[tag] = off
	}
	for _, tag := range []string{"head", "hhea", "hmtx", "maxp", "cmap"} {
		if tables[tag] == nil {
			return nil, fmt.Errorf("sfnt: no %s table", tag)
		}
	}
	f := &Font{data: data}
	f.unitsPerEm = u16(tables["head"], 18)
	if f.unitsPerEm == 0 {
		return nil, errors.New("sfnt: unitsPerEm is 0")
	}
	f.longLoca = i16(tables["head"], 50) != 0
	f.numGlyphs = int(u16(tables["maxp"], 4))
	nh := int(u16(tables["hhea"], 34))
	hmtx := tables["hmtx"]
	f.advances = make([]uint16, f.numGlyphs)
	var last uint16
	for g := 0; g < f.numGlyphs; g++ {
		if g < nh {
			last = u16(hmtx, 4*g)
		}
		f.advances[g] = last
	}
	var err error
	if f.cmap, err = parseCmap(tables["cmap"]); err != nil {
		return nil, err
	}
	if off, ok := offsets["GPOS"]; ok {
		f.kern = f.kernSubtables(off)
	}
	f.glyf, f.loca = tables["glyf"], tables["loca"]
	f.ascender, f.descender = i16(tables["hhea"], 4), i16(tables["hhea"], 6)
	f.gsub, f.gpos = -1, -1
	if off, ok := offsets["GSUB"]; ok {
		f.gsub = off
	}
	if off, ok := offsets["GPOS"]; ok {
		f.gpos = off
	}
	return f, nil
}

// UnitsPerEm gives the size of the em square in font units.
func (f *Font) UnitsPerEm() int { return int(f.unitsPerEm) }

// NumGlyphs gives the number of glyphs.
func (f *Font) NumGlyphs() int { return f.numGlyphs }

// GlyphIndex gives the glyph of a code point, or 0 (.notdef).
func (f *Font) GlyphIndex(r rune) uint16 { return f.cmap[r] }

// Advance gives the advance width of a glyph in font units.
func (f *Font) Advance(g uint16) int {
	if int(g) >= len(f.advances) {
		return 0
	}
	return int(f.advances[g])
}

// parseCmap picks the subtable as opentype.js does: the last Unicode
// subtable in the directory, and reads format 4 or 12 the same way.
func parseCmap(b []byte) (map[rune]uint16, error) {
	n := int(u16(b, 2))
	offset := -1
	for i := n - 1; i >= 0; i-- {
		pid, eid := u16(b, 4+8*i), u16(b, 6+8*i)
		ok := pid == 3 && (eid == 0 || eid == 1 || eid == 10) ||
			pid == 0 && (eid <= 4 || eid == 6) ||
			pid == 1 && eid == 0
		if ok && offset <= 0 {
			offset = int(u32(b, 8+8*i))
		}
	}
	if offset < 0 {
		return nil, errors.New("sfnt: no cmap subtable")
	}
	m := map[rune]uint16{}
	switch u16(b, offset) {
	case 4:
		seg := int(u16(b, offset+6)) / 2
		ends, starts := offset+14, offset+16+2*seg
		deltas, ranges := offset+16+4*seg, offset+16+6*seg
		prevEnd := -1
		for i := 0; i < seg-1; i++ {
			end, start := int(u16(b, ends+2*i)), int(u16(b, starts+2*i))
			delta, ro := int(i16(b, deltas+2*i)), int(u16(b, ranges+2*i))
			for c := max(start, prevEnd+1); c <= end; c++ {
				var g int
				if ro != 0 {
					g = int(u16(b, ranges+2*i+ro+(c-start)*2))
					if g != 0 {
						g = (g + delta) & 0xFFFF
					}
				} else {
					g = (c + delta) & 0xFFFF
				}
				m[rune(c)] = uint16(g)
			}
			prevEnd = max(prevEnd, end)
		}
	case 12:
		groups := int(u32(b, offset+12))
		for i := 0; i < groups; i++ {
			r := offset + 16 + 12*i
			start, end, g := u32(b, r), u32(b, r+4), u32(b, r+8)
			if end-start > 0x10FFFF {
				return nil, errors.New("sfnt: bad cmap group")
			}
			for c := start; c <= end; c++ {
				m[rune(c)] = uint16(g)
				g++
			}
		}
	default:
		return nil, fmt.Errorf("sfnt: cmap format %d is not read", u16(b, offset))
	}
	return m, nil
}

// kernSubtables finds the pair adjustment subtables of the "kern"
// feature of the default script, as opentype.js getKerningTables does:
// the script DFLT (else latn), its default language, the first "kern"
// feature, and its lookups of type 2 (also inside extension lookups).
func (f *Font) kernSubtables(gpos int) []pairSubtable {
	d := f.data
	scripts := gpos + int(u16(d, gpos+4))
	features := gpos + int(u16(d, gpos+6))
	lookups := gpos + int(u16(d, gpos+8))
	script := -1
	for _, want := range []string{"DFLT", "latn"} {
		for i := 0; i < int(u16(d, scripts)); i++ {
			r := scripts + 2 + 6*i
			if r+6 <= len(d) && string(d[r:r+4]) == want {
				script = scripts + int(u16(d, r+4))
				break
			}
		}
		if script >= 0 {
			break
		}
	}
	if script < 0 {
		return nil
	}
	lang := int(u16(d, script))
	if lang == 0 {
		return nil
	}
	lang += script
	var lookupIndexes []int
	for i := 0; i < int(u16(d, lang+4)); i++ {
		fi := int(u16(d, lang+6+2*i))
		r := features + 2 + 6*fi
		if r+6 > len(d) || string(d[r:r+4]) != "kern" {
			continue
		}
		ft := features + int(u16(d, r+4))
		for j := 0; j < int(u16(d, ft+2)); j++ {
			lookupIndexes = append(lookupIndexes, int(u16(d, ft+4+2*j)))
		}
		break
	}
	var subs []pairSubtable
	for _, li := range lookupIndexes {
		if li >= int(u16(d, lookups)) {
			continue
		}
		lk := lookups + int(u16(d, lookups+2+2*li))
		typ := u16(d, lk)
		for j := 0; j < int(u16(d, lk+4)); j++ {
			st := lk + int(u16(d, lk+6+2*j))
			if typ == 9 {
				if u16(d, st+2) != 2 {
					break
				}
				st += int(u32(d, st+4))
			} else if typ != 2 {
				break
			}
			subs = append(subs, pairSubtable{off: st})
		}
	}
	return subs
}

// Kern gives the kerning between two glyphs in font units, as
// opentype.js Position.getKerningValue gives it: the x advance of the
// first value record of the first subtable that covers the left glyph
// and, for format 1, lists the right glyph. A format 2 subtable that
// covers the left glyph always answers.
func (f *Font) Kern(left, right uint16) int {
	d := f.data
	for _, s := range f.kern {
		st := s.off
		ci := coverageIndex(d, st+int(u16(d, st+2)), left)
		if ci < 0 {
			continue
		}
		vf1, vf2 := u16(d, st+4), u16(d, st+6)
		switch u16(d, st) {
		case 1:
			if ci >= int(u16(d, st+8)) {
				continue
			}
			ps := st + int(u16(d, st+10+2*ci))
			size := 2 + valueSize(vf1) + valueSize(vf2)
			for k := 0; k < int(u16(d, ps)); k++ {
				r := ps + 2 + size*k
				if u16(d, r) == right {
					return xAdvance(d, r+2, vf1)
				}
			}
		case 2:
			c1 := classOf(d, st+int(u16(d, st+8)), left)
			c2 := classOf(d, st+int(u16(d, st+10)), right)
			n1, n2 := int(u16(d, st+12)), int(u16(d, st+14))
			if c1 >= n1 || c2 >= n2 {
				return 0
			}
			size := valueSize(vf1) + valueSize(vf2)
			return xAdvance(d, st+16+(c1*n2+c2)*size, vf1)
		}
	}
	return 0
}

func valueSize(format uint16) int {
	n := 0
	for f := format; f != 0; f &= f - 1 {
		n++
	}
	return 2 * n
}

// xAdvance reads the XAdvance field of a value record, or 0 if the
// format has none.
func xAdvance(d []byte, r int, format uint16) int {
	if format&0x4 == 0 {
		return 0
	}
	o := 0
	if format&0x1 != 0 {
		o += 2
	}
	if format&0x2 != 0 {
		o += 2
	}
	return int(i16(d, r+o))
}

func coverageIndex(d []byte, c int, g uint16) int {
	switch u16(d, c) {
	case 1:
		n := int(u16(d, c+2))
		i := sort.Search(n, func(i int) bool { return u16(d, c+4+2*i) >= g })
		if i < n && u16(d, c+4+2*i) == g {
			return i
		}
	case 2:
		n := int(u16(d, c+2))
		i := sort.Search(n, func(i int) bool { return u16(d, c+4+6*i+2) >= g })
		if i < n {
			r := c + 4 + 6*i
			if start := u16(d, r); start <= g {
				return int(u16(d, r+4)) + int(g-start)
			}
		}
	}
	return -1
}

func classOf(d []byte, c int, g uint16) int {
	switch u16(d, c) {
	case 1:
		start, n := u16(d, c+2), int(u16(d, c+4))
		if g >= start && int(g-start) < n {
			return int(u16(d, c+6+2*int(g-start)))
		}
	case 2:
		n := int(u16(d, c+2))
		i := sort.Search(n, func(i int) bool { return u16(d, c+4+6*i+2) >= g })
		if i < n {
			r := c + 4 + 6*i
			if u16(d, r) <= g {
				return int(u16(d, r+4))
			}
		}
	}
	return 0
}
