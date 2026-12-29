package ir

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// FrameGap is the shortest space that ends a frame, in µs. The longest
// space inside a frame of these protocols is the 4.5 ms of the NEC
// leader.
const FrameGap = 8000

// maxPulse is the longest mark or space that a raw code can have, in µs:
// the Linux kernel sends no more than 500 ms in one write.
const maxPulse = 500000

// ParseDurations reads received pulses as text: "+2664 -888 +444 ...",
// where + is a mark and - is a space, in µs, as ir-ctl and mode2 print
// them. Commas and white space separate the values.
func ParseDurations(s string) ([]int, error) {
	var out []int
	for _, t := range fields(s) {
		if t[0] != '+' && t[0] != '-' {
			return nil, fmt.Errorf("ir: %q has no sign; use +N for a mark and -N for a space", t)
		}
		n, err := strconv.Atoi(t[1:])
		if err != nil || n < 0 {
			return nil, fmt.Errorf("ir: %q is not a duration in µs", t)
		}
		if t[0] == '-' {
			n = -n
		}
		out = append(out, n)
	}
	return out, nil
}

func fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
}

// ParseRaw reads one frame: marks and spaces in µs, from a mark to a
// mark, such as "2664 888 444 444" or "+2664 -888 +444 -444". With
// signs, the values must alternate from a mark.
func ParseRaw(s string) ([]uint32, error) {
	ts := fields(s)
	if len(ts) == 0 {
		return nil, errors.New("ir: a raw code needs marks and spaces in µs, such as \"+2664 -888 +444\"")
	}
	out := make([]uint32, 0, len(ts))
	for i, t := range ts {
		want := byte('+')
		if i%2 == 1 {
			want = '-'
		}
		if t[0] == '+' || t[0] == '-' {
			if t[0] != want {
				return nil, fmt.Errorf("ir: value %d (%q) must start with %c: marks and spaces alternate from a mark", i+1, t, want)
			}
			t = t[1:]
		}
		n, err := strconv.ParseUint(t, 10, 32)
		if err != nil || n == 0 || n > maxPulse {
			return nil, fmt.Errorf("ir: %q is not a duration from 1 to %d µs", ts[i], maxPulse)
		}
		out = append(out, uint32(n))
	}
	if len(out)%2 == 0 {
		return nil, errors.New("ir: a raw code must end with a mark: give an odd number of values")
	}
	return out, nil
}

// FormatRaw gives a pulse train as ParseRaw reads it: "+2664 -888 ...".
func FormatRaw(p []uint32) string {
	var b strings.Builder
	for i, d := range p {
		if i > 0 {
			b.WriteByte(' ')
		}
		if i%2 == 0 {
			b.WriteByte('+')
		} else {
			b.WriteByte('-')
		}
		b.WriteString(strconv.FormatUint(uint64(d), 10))
	}
	return b.String()
}

// Split cuts received pulses (+ mark, - space, in µs) into frames. A
// space of FrameGap or more ends a frame, and so does a mark straight
// after a mark (ir-ctl prints the end of a frame so). Two spaces in a
// row add up. Each frame starts and ends with a mark.
func Split(d []int) [][]uint32 {
	var out [][]uint32
	var cur []uint32
	end := func() {
		if len(cur)%2 == 0 && len(cur) > 0 {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			out = append(out, cur)
		}
		cur = nil
	}
	for _, v := range d {
		mark := len(cur)%2 == 0 // the next value in cur is a mark
		switch {
		case v > 0 && !mark:
			end()
			cur = append(cur, uint32(v))
		case v > 0:
			cur = append(cur, uint32(v))
		case len(cur) == 0:
			// A space before the first mark.
		case mark:
			// A space after a space.
			cur[len(cur)-1] += uint32(-v)
			if cur[len(cur)-1] >= FrameGap {
				end()
			}
		case -v >= FrameGap:
			end()
		default:
			cur = append(cur, uint32(-v))
		}
	}
	end()
	return out
}

// Decode gives the code of one frame. ok is false when no protocol of
// the package fits, and for a NEC repeat frame.
func Decode(p []uint32) (c Code, ok bool) {
	for _, d := range []func([]uint32) (Code, bool){decodeRC6, decodeNEC, decodeSIRC} {
		if c, ok := d(p); ok {
			return c, true
		}
	}
	return Code{}, false
}

// Run is a run of frames of one code in what a remote sent.
type Run struct {
	// Code is the code; Known is false when no protocol fits. Then Raw
	// is the first frame of the run.
	Code  Code
	Known bool
	Raw   []uint32
	// Frames is the number of frames of the run. A NEC repeat frame
	// counts in the run of the NEC code before it.
	Frames int
}

// String gives the code and the number of frames, as `tally ir learn`
// prints them: "rc6-6-28 0x0081A0C x3", or "raw +2664 -888 ... x1".
func (r Run) String() string {
	s := "raw " + FormatRaw(r.Raw)
	if r.Known {
		s = r.Code.String()
	}
	return s + " x" + strconv.Itoa(r.Frames)
}

// Runs decodes the frames of one press, and joins the frames of one code
// in a row. Unknown frames in a row join too.
func Runs(frames [][]uint32) []Run {
	var out []Run
	for _, f := range frames {
		var last *Run
		if len(out) > 0 {
			last = &out[len(out)-1]
		}
		if isNECRepeat(f) && last != nil && last.Known && last.Code.Protocol.Family == NEC {
			last.Frames++
			continue
		}
		c, ok := Decode(f)
		if last != nil && last.Known == ok && (!ok || last.Code == c) {
			last.Frames++
			continue
		}
		r := Run{Code: c, Known: ok, Frames: 1}
		if !ok {
			r.Raw = f
		}
		out = append(out, r)
	}
	return out
}
