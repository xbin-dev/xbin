// tiff_fax.go — the rows of a fax in a scan (tiff_read.go), as T.4 and T.6 pack
// them: a row by itself, as runs of white and black dots (Group 3), or by
// where it differs from the row before it (Group 4; in Group 3 all but every
// second or fourth row, where both machines can). golang.org/x/image/ccitt
// has Group 4, and Group 3 only as few programs write it: without the zeros
// that fill a row up, and never by differences.
package main

import (
	"io"
	"math/bits"
	"strings"
	"sync"
)

// The codes for runs of 0 to 63 dots, then of 64, 128 and so on to 1728, and
// of 1792 to 2560 of either colour. A longer run is several, up to one of
// fewer than 64.
const (
	faxWhite = `00110101 000111 0111 1000 1011 1100 1110 1111 10011 10100 00111 01000 001000 000011 110100 110101
101010 101011 0100111 0001100 0001000 0010111 0000011 0000100 0101000 0101011 0010011 0100100 0011000 00000010 00000011 00011010
00011011 00010010 00010011 00010100 00010101 00010110 00010111 00101000 00101001 00101010 00101011 00101100 00101101 00000100 00000101 00001010
00001011 01010010 01010011 01010100 01010101 00100100 00100101 01011000 01011001 01011010 01011011 01001010 01001011 00110010 00110011 00110100
11011 10010 010111 0110111 00110110 00110111 01100100 01100101 01101000 01100111 011001100 011001101 011010010 011010011
011010100 011010101 011010110 011010111 011011000 011011001 011011010 011011011 010011000 010011001 010011010 011000 010011011 `
	faxBlack = `0000110111 010 11 10 011 0011 0010 00011 000101 000100 0000100 0000101 0000111 00000100 00000111 000011000
0000010111 0000011000 0000001000 00001100111 00001101000 00001101100 00000110111 00000101000 00000010111 00000011000 000011001010 000011001011 000011001100 000011001101 000001101000 000001101001
000001101010 000001101011 000011010010 000011010011 000011010100 000011010101 000011010110 000011010111 000001101100 000001101101 000011011010 000011011011 000001010100 000001010101 000001010110 000001010111
000001100100 000001100101 000001010010 000001010011 000000100100 000000110111 000000111000 000000100111 000000101000 000001011000 000001011001 000000101011 000000101100 000001011010 000001100110 000001100111
0000001111 000011001000 000011001001 000001011011 000000110011 000000110100 000000110101 0000001101100 0000001101101 0000001001010 0000001001011 0000001001100 0000001001101 0000001110010
0000001110011 0000001110100 0000001110101 0000001110110 0000001110111 0000001010010 0000001010011 0000001010100 0000001010101 0000001011010 0000001011011 0000001100100 0000001100101 `
	faxLong = `00000001000 00000001100 00000001101 000000010010 000000010011 000000010100 000000010101 000000010110 000000010111 000000011100 000000011101 000000011110 000000011111`

	faxLongest = 13 // bits of a code
)

type faxRun struct{ dots, bits int16 } // (0 bits: no code)

// faxRuns are the white runs and the black ones by the next faxLongest bits.
var faxRuns = sync.OnceValue(func() *[2][1 << faxLongest]faxRun {
	var all [2][1 << faxLongest]faxRun
	for colour, codes := range [...]string{faxWhite + faxLong, faxBlack + faxLong} {
		for i, code := range strings.Fields(codes) {
			dots, at := i, 0
			if i > 63 {
				dots = 64 * (i - 63)
			}
			for _, bit := range code {
				at = at<<1 | int(bit-'0')
			}
			free := faxLongest - len(code)
			for k := range 1 << free {
				all[colour][at<<free|k] = faxRun{int16(dots), int16(len(code))}
			}
		}
	}
	return &all
})

// faxRows gives a strip's rows to who reads it, one with each Read: eight
// dots a byte, the first in its highest bit, black ones set.
type faxRows struct {
	in    []byte
	at    int // which bit
	wide  int
	kind  int   // packedRLE, packedG3, packedG4
	mixed bool  // (Group 3) some rows by differences: each says whether it is one
	marks bool  // (Group 3) there are marks between the rows
	was   []int // where the row before changes its colour, the first dot that is black first
	now   []int
}

func (f *faxRows) Read(row []byte) (int, error) {
	if !f.next() {
		return 0, io.EOF
	}
	clear(row)
	for i := 0; i < len(f.now); i += 2 {
		to := f.wide
		if i+1 < len(f.now) {
			to = f.now[i+1]
		}
		blacken(row, f.now[i], to)
	}
	return len(row), nil
}

func blacken(row []byte, from, to int) {
	for ; from < to && from&7 != 0; from++ {
		row[from>>3] |= 0x80 >> (from & 7)
	}
	for ; from+8 <= to; from += 8 {
		row[from>>3] = 0xFF
	}
	for ; from < to; from++ {
		row[from>>3] |= 0x80 >> (from & 7)
	}
}

// next unpacks a row; false: there is none any more. Of a Group 3 fax one
// that was spoilt on the line is as the one before it, or what its codes still
// say, and the next begins at the next mark.
func (f *faxRows) next() bool {
	f.was, f.now = f.now, f.was[:0]
	differs := f.kind == packedG4
	switch f.kind {
	case packedRLE: // (it has no marks: each row begins with a byte)
		f.at = (f.at + 7) &^ 7
	case packedG3:
		marks, first := 0, f.at
		for ; f.mark(); marks++ {
			f.marks = true
			if marks == 0 {
				first = f.at
			}
			if f.mixed {
				differs = f.peek(1) == 0
				f.at++
			}
		}
		switch {
		case marks > 2: // the end
			return false
		case marks == 2: // a row was lost between them: there is none to read here
			f.at, differs = first, false
		}
	}
	if f.at >= 8*len(f.in) {
		return false
	}
	ok := differs && f.byDifference() || !differs && f.byItself()
	if f.kind != packedG3 {
		return ok
	}
	if !ok {
		f.now = append(f.now[:0], f.was...)
	}
	if !ok || f.marks { // (one that was spoilt may be full before its codes are over: they are no other row)
		f.seek()
	}
	return true
}

// peek is the next n bits (zeros after the end).
func (f *faxRows) peek(n int) int {
	v := 0
	for i := f.at >> 3; i < f.at>>3+3; i++ {
		if v <<= 8; i < len(f.in) {
			v |= int(f.in[i])
		}
	}
	return v << (f.at & 7) & 0xFFFFFF >> (24 - n)
}

// mark goes past the mark between two rows, if one is next: eleven zeros or
// more, and a one. (Nothing but zeros is the end.)
func (f *faxRows) mark() bool {
	for at := f.at; at < 8*len(f.in); at++ {
		if f.in[at>>3]&(0x80>>(at&7)) == 0 {
			continue
		}
		if at-f.at < 11 {
			return false
		}
		f.at = at + 1
		return true
	}
	f.at = 8 * len(f.in)
	return false
}

// seek goes to the next mark, or to the end.
func (f *faxRows) seek() {
	for zeros := 0; f.at < 8*len(f.in); f.at++ {
		if f.in[f.at>>3]&(0x80>>(f.at&7)) == 0 {
			zeros++
		} else if zeros >= 11 {
			f.at -= 11
			return
		} else {
			zeros = 0
		}
	}
}

// run is how many dots of a colour (0: white) come next; -1: that is no code.
func (f *faxRows) run(colour int) int {
	for dots := 0; dots <= f.wide; {
		r := faxRuns()[colour][f.peek(faxLongest)]
		if r.bits == 0 {
			break
		}
		f.at += int(r.bits)
		if dots += int(r.dots); r.dots < 64 {
			return dots
		}
	}
	return -1
}

// turn: the colour changes at a dot. (It is black where there were an odd
// number of changes; twice at the same dot is none.)
func (f *faxRows) turn(at int) {
	at = min(at, f.wide)
	if n := len(f.now); n > 0 && f.now[n-1] == at {
		f.now = f.now[:n-1]
	} else {
		f.now = append(f.now, at)
	}
}

func (f *faxRows) byItself() bool {
	for at, colour := 0, 0; at < f.wide; colour ^= 1 {
		dots := f.run(colour)
		if dots < 0 {
			return false
		}
		at += dots
		f.turn(at)
	}
	return true
}

func (f *faxRows) byDifference() bool {
	above := func(i int) int { // the row before changes there
		if i < len(f.was) {
			return f.was[i]
		}
		return f.wide
	}
	for at, i := -1, 0; at < f.wide; {
		// the first change above that is right of here and to the other colour
		colour := len(f.now) & 1
		for ; i > 0 && above(i-1) > at; i-- {
		}
		for ; above(i) <= at || i&1 != colour; i++ {
		}
		beside, n := 0, 0
		switch v := f.peek(7); {
		case v>>6 == 1:
			n = 1
		case v>>4 == 0b011:
			beside, n = 1, 3
		case v>>4 == 0b010:
			beside, n = -1, 3
		case v>>1 == 0b000011:
			beside, n = 2, 6
		case v>>1 == 0b000010:
			beside, n = -2, 6
		case v == 0b0000011:
			beside, n = 3, 7
		case v == 0b0000010:
			beside, n = -3, 7
		case v>>3 == 0b0001: // it goes on past two changes above
			f.at += 4
			at = above(i + 1)
			continue
		case v>>4 == 0b001: // two runs, as in a row by itself
			f.at += 3
			a := f.run(colour)
			b := f.run(colour ^ 1)
			if a < 0 || b < 0 {
				return false
			}
			at = max(at, 0) + a
			f.turn(at)
			at += b
			f.turn(at)
			continue
		default:
			return false
		}
		f.at += n
		to := above(i) + beside
		if to < max(at, 0) {
			return false
		}
		at = to
		f.turn(at)
	}
	return true
}

// reversed is b with the bits of each byte the other way round.
func reversed(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = bits.Reverse8(c)
	}
	return out
}
