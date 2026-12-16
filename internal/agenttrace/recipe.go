package agenttrace

// recipe.go — a request as a recipe: part entries (a chunk, by its ordinal
// in the capture) and literal entries (bytes), whose concatenation is the
// body. A call's recipe is kept as an edit of an earlier call's on the
// same side (client, upstream): what the two share at the front, what at
// the back, and the entries between — a coding agent's next request is its
// last one with a few messages more, so an edit is tens of bytes where the
// whole recipe of a long conversation is thousands of entries. Every
// editDepth-th recipe of a side is kept whole, so rebuilding one applies a
// bounded number of edits.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// editDepth bounds a chain of edits.
const editDepth = 64

// ent is one recipe entry: a chunk's ordinal (ord >= 0), or literal bytes.
type ent struct {
	ord int
	lit []byte
}

func (e ent) isLit() bool { return e.ord < 0 }

func (e ent) same(o ent) bool {
	if e.ord >= 0 || o.ord >= 0 {
		return e.ord == o.ord
	}
	return bytes.Equal(e.lit, o.lit)
}

// MarshalJSON: an ordinal is a number; a literal a string, or {"b":
// base64} when its bytes are not UTF-8.
func (e ent) MarshalJSON() ([]byte, error) {
	if e.ord >= 0 {
		return json.Marshal(e.ord)
	}
	if utf8.Valid(e.lit) {
		return json.Marshal(string(e.lit))
	}
	return json.Marshal(map[string]string{"b": base64.StdEncoding.EncodeToString(e.lit)})
}

func (e *ent) UnmarshalJSON(b []byte) error {
	switch {
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		e.ord, e.lit = -1, []byte(s)
	case len(b) > 0 && b[0] == '{':
		var m struct{ B string }
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		raw, err := base64.StdEncoding.DecodeString(m.B)
		if err != nil {
			return err
		}
		e.ord, e.lit = -1, raw
	default:
		if err := json.Unmarshal(b, &e.ord); err != nil {
			return err
		}
		if e.ord < 0 {
			return errors.New("a negative ordinal")
		}
	}
	return nil
}

// recipe is a C frame's recipe of one side.
type recipe struct {
	Sha   string `json:"sha"`   // the body's SHA-256, hex
	Len   int    `json:"len"`   // its bytes
	Parts int    `json:"parts"` // part entries
	Total int    `json:"total"` // entries
	Path  string `json:"path"`  // the route it went to
	Wire  string `json:"wire"`  // chat | responses
	// Base is the call whose recipe of this side it edits (0: none: Mid is
	// the whole); Pre and Suf how many entries of Base's it keeps at the
	// front and the back.
	Base  int   `json:"base,omitempty"`
	Pre   int   `json:"pre,omitempty"`
	Suf   int   `json:"suf,omitempty"`
	Mid   []ent `json:"mid"`
	depth int   // the edits under it (in memory)
}

// edit makes the recipe of ents as an edit of prev (the entries of call
// base's recipe of the same side, at depth), or whole.
func edit(ents, prev []ent, base, depth int) recipe {
	if prev == nil || base == 0 || depth+1 >= editDepth {
		return recipe{Mid: ents}
	}
	pre := 0
	for pre < len(ents) && pre < len(prev) && ents[pre].same(prev[pre]) {
		pre++
	}
	suf := 0
	for suf < len(ents)-pre && suf < len(prev)-pre && ents[len(ents)-1-suf].same(prev[len(prev)-1-suf]) {
		suf++
	}
	if pre == 0 && suf == 0 {
		return recipe{Mid: ents}
	}
	mid := ents[pre : len(ents)-suf]
	return recipe{Base: base, Pre: pre, Suf: suf, Mid: mid, depth: depth + 1}
}

// apply is r's entries over base's (the entries of r.Base's recipe).
func (r recipe) apply(base []ent) ([]ent, error) {
	if r.Base == 0 {
		return r.Mid, nil
	}
	if r.Pre+r.Suf > len(base) {
		return nil, errors.New("a recipe's edit does not fit the one it edits")
	}
	out := make([]ent, 0, r.Pre+len(r.Mid)+r.Suf)
	out = append(out, base[:r.Pre]...)
	out = append(out, r.Mid...)
	return append(out, base[len(base)-r.Suf:]...), nil
}
