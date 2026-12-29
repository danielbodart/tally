package sfnt

import "unicode/utf8"

// Glyph is one shaped glyph, in font units.
type Glyph struct {
	ID uint16
	// Cluster is the byte index in the text of the first code point of
	// the glyph.
	Cluster  int
	XAdvance int
	XOffset  int
	YOffset  int
}

// Shape maps a left-to-right text to glyphs as rustybuzz (HarfBuzz) does
// with the default features for this font: the GSUB "liga" ligatures and
// the GPOS "kern" pair adjustments. resvg lays out text in this way.
// Unlike opentype.js, each kern lookup adds its own value, and
// ligatures are made.
func (f *Font) Shape(text string) []Glyph {
	gs := make([]Glyph, 0, len(text))
	for i, r := range text {
		if r == utf8.RuneError {
			r = 0xFFFD
		}
		g := f.GlyphIndex(r)
		gs = append(gs, Glyph{ID: g, Cluster: i})
	}
	if f.gsub >= 0 {
		for _, li := range f.featureLookups(f.gsub, "liga") {
			gs = f.applyLigatures(li, gs)
		}
	}
	for i := range gs {
		gs[i].XAdvance = f.Advance(gs[i].ID)
	}
	if f.gpos >= 0 {
		for _, li := range f.featureLookups(f.gpos, "kern") {
			f.applyPairs(li, gs)
		}
	}
	return gs
}

// featureLookups gives the lookups of a feature for the script latn
// (else DFLT) and its default language, sorted as HarfBuzz applies them.
func (f *Font) featureLookups(table int, tag string) []int {
	d := f.data
	scripts := table + int(u16(d, table+4))
	features := table + int(u16(d, table+6))
	script := -1
	for _, want := range []string{"latn", "DFLT"} {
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
	if script < 0 || u16(d, script) == 0 {
		return nil
	}
	lang := script + int(u16(d, script))
	var out []int
	for i := 0; i < int(u16(d, lang+4)); i++ {
		fi := int(u16(d, lang+6+2*i))
		r := features + 2 + 6*fi
		if r+6 > len(d) || string(d[r:r+4]) != tag {
			continue
		}
		ft := features + int(u16(d, r+4))
		for j := 0; j < int(u16(d, ft+2)); j++ {
			out = append(out, int(u16(d, ft+4+2*j)))
		}
	}
	// HarfBuzz applies the lookups of a stage in lookup order.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// subtables gives the type and the subtables of a lookup, with the
// extension lookups unwrapped.
func (f *Font) subtables(table, li, extType int) (int, []int) {
	d := f.data
	lookups := table + int(u16(d, table+8))
	if li >= int(u16(d, lookups)) {
		return 0, nil
	}
	lk := lookups + int(u16(d, lookups+2+2*li))
	typ := int(u16(d, lk))
	lt := typ
	var subs []int
	for j := 0; j < int(u16(d, lk+4)); j++ {
		st := lk + int(u16(d, lk+6+2*j))
		if lt == extType {
			typ = int(u16(d, st+2))
			st += int(u32(d, st+4))
		}
		subs = append(subs, st)
	}
	return typ, subs
}

// applyLigatures applies a GSUB lookup of type 4.
func (f *Font) applyLigatures(li int, gs []Glyph) []Glyph {
	typ, subs := f.subtables(f.gsub, li, 7)
	if typ != 4 {
		return gs
	}
	d := f.data
	out := gs[:0:0]
	for i := 0; i < len(gs); {
		done := false
		for _, st := range subs {
			ci := coverageIndex(d, st+int(u16(d, st+2)), gs[i].ID)
			if ci < 0 || ci >= int(u16(d, st+4)) {
				continue
			}
			set := st + int(u16(d, st+6+2*ci))
			for k := 0; k < int(u16(d, set)) && !done; k++ {
				lig := set + int(u16(d, set+2+2*k))
				n := int(u16(d, lig+2))
				if n < 1 || i+n > len(gs) {
					continue
				}
				match := true
				for c := 1; c < n; c++ {
					if u16(d, lig+4+2*(c-1)) != gs[i+c].ID {
						match = false
						break
					}
				}
				if match {
					out = append(out, Glyph{ID: u16(d, lig), Cluster: gs[i].Cluster})
					i += n
					done = true
				}
			}
			if done {
				break
			}
		}
		if !done {
			out = append(out, gs[i])
			i++
		}
	}
	return out
}

// applyPairs applies a GPOS lookup of type 2, as HarfBuzz does: for each
// glyph, the first subtable that applies to it and the next glyph.
func (f *Font) applyPairs(li int, gs []Glyph) {
	typ, subs := f.subtables(f.gpos, li, 9)
	if typ != 2 {
		return
	}
	d := f.data
	for i := 0; i+1 < len(gs); {
		skip := false
		for _, st := range subs {
			ci := coverageIndex(d, st+int(u16(d, st+2)), gs[i].ID)
			if ci < 0 {
				continue
			}
			vf1, vf2 := u16(d, st+4), u16(d, st+6)
			r1, r2 := -1, -1
			switch u16(d, st) {
			case 1:
				if ci >= int(u16(d, st+8)) {
					continue
				}
				ps := st + int(u16(d, st+10+2*ci))
				size := 2 + valueSize(vf1) + valueSize(vf2)
				for k := 0; k < int(u16(d, ps)); k++ {
					r := ps + 2 + size*k
					if u16(d, r) == gs[i+1].ID {
						r1, r2 = r+2, r+2+valueSize(vf1)
						break
					}
				}
			case 2:
				c1 := classOf(d, st+int(u16(d, st+8)), gs[i].ID)
				c2 := classOf(d, st+int(u16(d, st+10)), gs[i+1].ID)
				n1, n2 := int(u16(d, st+12)), int(u16(d, st+14))
				if c1 < n1 && c2 < n2 {
					size := valueSize(vf1) + valueSize(vf2)
					r1 = st + 16 + (c1*n2+c2)*size
					r2 = r1 + valueSize(vf1)
				}
			}
			if r1 < 0 {
				continue
			}
			applyValue(d, r1, vf1, &gs[i])
			applyValue(d, r2, vf2, &gs[i+1])
			skip = vf2 != 0
			break
		}
		if skip {
			i += 2
		} else {
			i++
		}
	}
}

func applyValue(d []byte, r int, format uint16, g *Glyph) {
	o := r
	if format&0x1 != 0 {
		g.XOffset += int(i16(d, o))
		o += 2
	}
	if format&0x2 != 0 {
		g.YOffset += int(i16(d, o))
		o += 2
	}
	if format&0x4 != 0 {
		g.XAdvance += int(i16(d, o))
	}
}
