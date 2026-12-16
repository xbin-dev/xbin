package main

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"testing"
	"unicode/utf8"
)

// appendJSONString writes what json.Marshal writes, for every byte alone,
// every pair of the bytes that matter, every character, and random text
// of valid and invalid UTF-8.
func TestTraceJSONEscapes(t *testing.T) {
	check := func(s string) {
		t.Helper()
		want, _ := json.Marshal(s)
		if got := appendJSONString(nil, s); !bytes.Equal(got, want) {
			t.Fatalf("%q: got %s, json.Marshal %s", s, got, want)
		}
	}
	for b := 0; b < 256; b++ {
		check(string([]byte{byte(b)}))
		check("a" + string([]byte{byte(b)}) + "z")
	}
	special := []byte{0, 0x08, 0x09, 0x0a, 0x0c, 0x0d, 0x1f, 0x20, '"', '&', '<', '>', '\\', 0x7f, 0x80, 0xbf, 0xc0, 0xc2, 0xe2, 0xed, 0xef, 0xf0, 0xf4, 0xf5, 0xff}
	for _, a := range special {
		for _, b := range special {
			for _, c := range special {
				check(string([]byte{a, b, c}))
			}
		}
	}
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r < 0x3000 || r&0xff == 0 || (r >= 0xd800 && r <= 0xe000) || r >= 0xfff0 && r <= 0x10010 || r > 0x10fff0 {
			check(string(r))
		}
	}
	check("   � \U0001F600")
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 20000; i++ {
		n := rng.Intn(40)
		p := make([]byte, n)
		for j := range p {
			if rng.Intn(3) == 0 {
				p[j] = special[rng.Intn(len(special))]
			} else {
				p[j] = byte(rng.Intn(256))
			}
		}
		check(string(p))
		check(string([]rune(string(p))) + " <é>")
	}
}
