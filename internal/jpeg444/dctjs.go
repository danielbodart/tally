/*
  Copyright (c) 2008, Adobe Systems Incorporated
  All rights reserved.

  Redistribution and use in source and binary forms, with or without
  modification, are permitted provided that the following conditions are
  met:

  * Redistributions of source code must retain the above copyright notice,
    this list of conditions and the following disclaimer.

  * Redistributions in binary form must reproduce the above copyright
    notice, this list of conditions and the following disclaimer in the
    documentation and/or other materials provided with the distribution.

  * Neither the name of Adobe Systems Incorporated nor the names of its
    contributors may be used to endorse or promote products derived from
    this software without specific prior written permission.

  THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS
  IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO,
  THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR
  PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT OWNER OR
  CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL,
  EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO,
  PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
  PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
  LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
  NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
  SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
*/

package jpeg444

// This file is the forward DCT and quantization of jpeg-js 0.4.4
// (lib/encoder.js, fDCTQuant), which the TS tally used: a float AAN DCT.
// Its float64 operations are in the same order as in JavaScript, so the
// coefficients are the same.

type block [blockSize]int32

const blockSize = 8 * 8

// fdtbl is jpeg-js's fdtbl_Y and fdtbl_UV at quality 100: each
// quantization value is 1, so both tables are the same.
var fdtbl = func() (t [blockSize]float64) {
	aasf := [8]float64{1.0, 1.387039845, 1.306562965, 1.175875602, 1.0, 0.785694958, 0.541196100, 0.275899379}
	for row := 0; row < 8; row++ {
		for col := 0; col < 8; col++ {
			t[8*row+col] = 1.0 / (1 * aasf[row] * aasf[col] * 8.0)
		}
	}
	return t
}()

// fdctQuant gives the quantized DCT coefficients of b, in natural order.
func fdctQuant(b *block, out *[blockSize]int32) {
	var data [blockSize]float64
	for i, v := range b {
		data[i] = float64(v)
	}
	// Pass 1: rows. Pass 2: columns.
	for pass := 0; pass < 2; pass++ {
		step, next := 1, 8
		if pass == 1 {
			step, next = 8, 1
		}
		for i := 0; i < 8; i++ {
			o := i * next
			d0, d1, d2, d3 := data[o], data[o+step], data[o+2*step], data[o+3*step]
			d4, d5, d6, d7 := data[o+4*step], data[o+5*step], data[o+6*step], data[o+7*step]
			tmp0 := d0 + d7
			tmp7 := d0 - d7
			tmp1 := d1 + d6
			tmp6 := d1 - d6
			tmp2 := d2 + d5
			tmp5 := d2 - d5
			tmp3 := d3 + d4
			tmp4 := d3 - d4

			// Even part.
			tmp10 := tmp0 + tmp3
			tmp13 := tmp0 - tmp3
			tmp11 := tmp1 + tmp2
			tmp12 := tmp1 - tmp2
			data[o] = tmp10 + tmp11
			data[o+4*step] = tmp10 - tmp11
			z1 := (tmp12 + tmp13) * 0.707106781
			data[o+2*step] = tmp13 + z1
			data[o+6*step] = tmp13 - z1

			// Odd part.
			tmp10 = tmp4 + tmp5
			tmp11 = tmp5 + tmp6
			tmp12 = tmp6 + tmp7
			z5 := (tmp10 - tmp12) * 0.382683433
			z2 := 0.541196100*tmp10 + z5
			z4 := 1.306562965*tmp12 + z5
			z3 := tmp11 * 0.707106781
			z11 := tmp7 + z3
			z13 := tmp7 - z3
			data[o+5*step] = z13 + z2
			data[o+3*step] = z13 - z2
			data[o+step] = z11 + z4
			data[o+7*step] = z11 - z4
		}
	}
	// Quantize and descale, and round half away from zero, as
	// (v > 0 ? (v + 0.5)|0 : (v - 0.5)|0).
	for i, v := range data {
		q := v * fdtbl[i]
		if q > 0 {
			out[i] = int32(q + 0.5)
		} else {
			out[i] = int32(q - 0.5)
		}
	}
}

// unzig maps from the zig-zag ordering to the natural ordering. It is
// from Go's image/jpeg (Go 1.27.5, BSD licence: see LICENSE-go).
// value is 16, which means first column (16%8 == 0) and third row (16/8 == 2).
var unzig = [blockSize]int{
	0, 1, 8, 16, 9, 2, 3, 10,
	17, 24, 32, 25, 18, 11, 4, 5,
	12, 19, 26, 33, 40, 48, 41, 34,
	27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36,
	29, 22, 15, 23, 30, 37, 44, 51,
	58, 59, 52, 45, 38, 31, 39, 46,
	53, 60, 61, 54, 47, 55, 62, 63,
}
