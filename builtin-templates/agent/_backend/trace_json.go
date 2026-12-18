// trace_json.go — JSON text appended the way encoding/json's Marshal
// writes it (HTML characters, U+2028 and U+2029 escaped; a byte that is not
// UTF-8 as this Go writes it: jsonInvalid), without a value or an
// allocation per string: the recipe builder (trace_recipe.go) writes a
// request's strings straight into its body. TestTraceJSONEscapes holds it
// to json.Marshal for every byte, every character and random text.
package main

import (
	"encoding/json"
	"unicode/utf8"
)

// jsonInvalid is what this Go's encoding/json writes for a byte that is not
// UTF-8: the escape \ufffd up to Go 1.26, the character U+FFFD itself from
// Go 1.27. Asked of the encoder once, so a body written here is json's own
// bytes whichever Go built the backend (a workspace's base image carries
// its own) — a request that held such a byte goes out as it did before the
// builder wrote it (D354).
var jsonInvalid = func() string {
	b, err := json.Marshal("\x80")
	if err != nil || len(b) < 3 {
		return "\uFFFD" // (never: Marshal of a string does not fail)
	}
	return string(b[1 : len(b)-1])
}()

const traceHex = "0123456789abcdef"

// jsonPlain: an ASCII byte written as itself.
var jsonPlain = func() (t [utf8.RuneSelf]bool) {
	for b := 0x20; b < utf8.RuneSelf; b++ {
		t[b] = b != '"' && b != '\\' && b != '<' && b != '>' && b != '&'
	}
	return t
}()

// appendJSONInner appends s as the inside of a JSON string.
func appendJSONInner(dst []byte, s string) []byte {
	start := 0
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if jsonPlain[b] {
				i++
				continue
			}
			dst = append(dst, s[start:i]...)
			switch b {
			case '"', '\\':
				dst = append(dst, '\\', b)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', traceHex[b>>4], traceHex[b&0xf])
			}
			i++
			start = i
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && size == 1 {
			dst = append(dst, s[start:i]...)
			dst = append(dst, jsonInvalid...)
			i++
			start = i
			continue
		}
		if c == ' ' || c == ' ' {
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', traceHex[c&0xf])
			i += size
			start = i
			continue
		}
		i += size
	}
	return append(dst, s[start:]...)
}

// appendJSONString appends s as a JSON string.
func appendJSONString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	dst = appendJSONInner(dst, s)
	return append(dst, '"')
}
