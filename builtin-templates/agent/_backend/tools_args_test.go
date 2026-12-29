package main

import (
	"encoding/json"
	"testing"
)

// A tool's numbers are float64s, as each of them takes them, but for a whole
// one that wouldn't keep its digits.
func TestToolArgumentsKeepLongNumbers(t *testing.T) {
	const raw = `{"id":1234567890123456789,"n":12,"x":0.12345678901234567,"card":4111111111111111,"e":1234567890123456789e2,"list":[9007199254740993,{"k":-9007199254740993}],"s":"1234567890123456789"}`
	m := decodeArgs(raw)
	if n, ok := m["n"].(float64); !ok || n != 12 {
		t.Errorf("n: %T %v", m["n"], m["n"])
	}
	for _, k := range []string{"x", "card", "e"} {
		if _, ok := m[k].(float64); !ok {
			t.Errorf("%s: %T %v", k, m[k], m[k])
		}
	}
	b, err := json.Marshal(map[string]any{"id": m["id"], "list": m["list"], "s": m["s"]})
	if want := `{"id":1234567890123456789,"list":[9007199254740993,{"k":-9007199254740993}],"s":"1234567890123456789"}`; err != nil || string(b) != want {
		t.Errorf("%v %s", err, b)
	}
	for _, bad := range []string{``, `[1]`, `{"a":1234567890123456789`, `{"a":1234567890123456789} x`} {
		if m := decodeArgs(bad); m == nil || len(m) > 0 {
			t.Errorf("%q: %v", bad, m)
		}
	}
}
