package agenttrace

// shapes_test.go — the contract's validator in Go (a port of
// web/trace/model/validate.js), read from sdk/acp/testdata/trace/shapes.json
// so it cannot drift from the protocol page: every answer this package
// gives is checked against it, strictly (no field the shape lacks).

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

type shapeField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Optional bool   `json:"optional"`
	Nullable bool   `json:"nullable"`
}

type shapesFile struct {
	RefKinds []string                   `json:"refKinds"`
	Enums    map[string]json.RawMessage `json:"enums"`
	Unions   map[string]struct {
		Has   string            `json:"has"`
		Yes   string            `json:"yes"`
		No    string            `json:"no"`
		By    string            `json:"by"`
		Cases map[string]string `json:"cases"`
		Else  string            `json:"else"`
	} `json:"unions"`
	Shapes map[string]struct {
		Fields []shapeField `json:"fields"`
	} `json:"shapes"`
	Reads []struct {
		Name    string `json:"name"`
		Request string `json:"request"`
		Answer  string `json:"answer"`
	} `json:"reads"`
	EventFields map[string]struct {
		Required []string `json:"required"`
		Optional []string `json:"optional"`
	} `json:"eventFields"`
	ProvFields map[string]struct {
		Required []string `json:"required"`
		Optional []string `json:"optional"`
	} `json:"provFields"`
	CallCols json.RawMessage `json:"callCols"`
	Limits   map[string]int  `json:"limits"`

	enums map[string][]string
}

var (
	contractOnce sync.Once
	contract     *shapesFile
	hashRe       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func loadContract(t *testing.T) *shapesFile {
	t.Helper()
	contractOnce.Do(func() {
		raw, err := os.ReadFile(filepath.Join("..", "..", "sdk", "acp", "testdata", "trace", "shapes.json"))
		if err != nil {
			panic(err)
		}
		var s shapesFile
		if err := json.Unmarshal(raw, &s); err != nil {
			panic(err)
		}
		s.enums = map[string][]string{}
		for k, v := range s.Enums {
			var vals []string
			if json.Unmarshal(v, &vals) != nil {
				var x struct {
					Values []string `json:"values"`
				}
				_ = json.Unmarshal(v, &x)
				vals = x.Values
			}
			s.enums[k] = vals
		}
		contract = &s
	})
	return contract
}

// answerOf is the shape a read answers.
func (s *shapesFile) answerOf(read string) string {
	for _, r := range s.Reads {
		if r.Name == read {
			return r.Answer
		}
	}
	return ""
}

// validate is the problems of v (decoded JSON) against typ.
func (s *shapesFile) validate(typ string, v any) []string {
	var out []string
	s.check(typ, v, typ, &out)
	return out
}

func (s *shapesFile) check(typ string, v any, path string, out *[]string) {
	typ = strings.TrimSpace(typ)
	opt := strings.HasSuffix(typ, "?")
	typ = strings.TrimSuffix(typ, "?")
	nullable := false
	if alts := strings.Split(typ, "|"); len(alts) == 2 && (alts[1] == "null" || alts[0] == "null") {
		nullable = true
		typ = alts[0]
		if alts[0] == "null" {
			typ = alts[1]
		}
	}
	if v == missing {
		if !opt {
			*out = append(*out, path+": missing")
		}
		return
	}
	if v == nil {
		if !nullable {
			*out = append(*out, path+": null")
		}
		return
	}
	s.core(typ, v, path, out)
}

// missing marks an absent field.
var missing = &struct{}{}

func (s *shapesFile) core(typ string, v any, path string, out *[]string) {
	bad := func(what string) {
		b, _ := json.Marshal(v)
		*out = append(*out, fmt.Sprintf("%s: %.80s is not %s", path, b, what))
	}
	if strings.HasSuffix(typ, "]") {
		i := strings.LastIndex(typ, "[")
		elem, n := typ[:i], typ[i+1:len(typ)-1]
		arr, ok := v.([]any)
		if !ok {
			bad("an array")
			return
		}
		if n != "" && fmt.Sprint(len(arr)) != n {
			*out = append(*out, fmt.Sprintf("%s: %d items, not %s", path, len(arr), n))
		}
		for i, x := range arr {
			if x == nil {
				*out = append(*out, fmt.Sprintf("%s[%d]: null", path, i))
				continue
			}
			s.core(elem, x, fmt.Sprintf("%s[%d]", path, i), out)
		}
		return
	}
	if strings.HasPrefix(typ, "map<") {
		m, ok := v.(map[string]any)
		if !ok {
			bad("an object")
			return
		}
		for k, x := range m {
			if x == nil {
				*out = append(*out, path+"."+k+": null")
				continue
			}
			s.core(typ[4:len(typ)-1], x, path+"."+k, out)
		}
		return
	}
	switch typ {
	case "str":
		if _, ok := v.(string); !ok {
			bad("a string")
		}
		return
	case "int":
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) {
			bad("an integer")
		}
		return
	case "num":
		if _, ok := v.(float64); !ok {
			bad("a number")
		}
		return
	case "bool":
		if _, ok := v.(bool); !ok {
			bad("a boolean")
		}
		return
	case "obj":
		if _, ok := v.(map[string]any); !ok {
			bad("an object")
		}
		return
	case "any":
		return
	case "hash":
		if str, ok := v.(string); !ok || !hashRe.MatchString(str) {
			bad("a hash")
		}
		return
	case "ref":
		str, ok := v.(string)
		k, id, found := strings.Cut(str, ":")
		if !ok || !found || id == "" || !slices.Contains(s.RefKinds, k) {
			bad("a ref")
		}
		return
	}
	if vals, ok := s.enums[typ]; ok {
		str, _ := v.(string)
		if !slices.Contains(vals, str) {
			bad("a " + typ)
		}
		return
	}
	if u, ok := s.Unions[typ]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			bad("an object")
			return
		}
		name := u.No
		switch {
		case u.Has != "":
			if _, has := m[u.Has]; has {
				name = u.Yes
			}
		default:
			k, _ := m[u.By].(string)
			name = u.Else
			if c, ok := u.Cases[k]; ok {
				name = c
			}
		}
		s.shape(name, m, path, out)
		return
	}
	m, ok := v.(map[string]any)
	if !ok {
		bad("an object (" + typ + ")")
		return
	}
	s.shape(typ, m, path, out)
}

func (s *shapesFile) shape(name string, m map[string]any, path string, out *[]string) {
	sh, ok := s.Shapes[name]
	if !ok {
		*out = append(*out, path+": no shape "+name)
		return
	}
	names := map[string]bool{}
	for _, f := range sh.Fields {
		names[f.Name] = true
		x, has := m[f.Name]
		if !has {
			x = missing
		}
		s.check(f.Type, x, path+"."+f.Name, out)
	}
	for k := range m {
		if !names[k] {
			*out = append(*out, path+"."+k+": not a field of "+name)
		}
	}
	var rows map[string]struct {
		Required []string `json:"required"`
		Optional []string `json:"optional"`
	}
	own := map[string]bool{"kind": true}
	switch name {
	case "Event":
		rows = s.EventFields
		for _, f := range s.Shapes["StepBase"].Fields {
			own[f.Name] = true
		}
	case "Prov":
		rows = s.ProvFields
	default:
		return
	}
	kind, _ := m["kind"].(string)
	row, ok := rows[kind]
	if !ok {
		return
	}
	for _, k := range row.Required {
		if _, has := m[k]; !has {
			*out = append(*out, path+"."+k+": missing (a "+kind+" has it)")
		}
	}
	for k := range m {
		if !own[k] && !slices.Contains(row.Required, k) && !slices.Contains(row.Optional, k) {
			*out = append(*out, path+"."+k+": a "+kind+" has no "+k)
		}
	}
}

// mustShape fails t when raw (a read's answer) is not the read's shape.
func mustShape(t *testing.T, read string, raw []byte) map[string]any {
	t.Helper()
	c := loadContract(t)
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s: not JSON: %v", read, err)
	}
	if probs := c.validate(c.answerOf(read), v); len(probs) > 0 {
		t.Fatalf("%s: not a %s:\n  %s", read, c.answerOf(read), strings.Join(probs[:min(len(probs), 12)], "\n  "))
	}
	m, _ := v.(map[string]any)
	return m
}

// The validator catches what it should: a sanity check on the port.
func TestValidatorCatches(t *testing.T) {
	c := loadContract(t)
	g := golden(t)
	var head map[string]any
	_ = json.Unmarshal(g.Connector["head"], &head)
	if p := c.validate("Head", head); len(p) > 0 {
		t.Fatalf("the golden connector head fails the port: %v", p)
	}
	head["extra"] = 1
	delete(head, "rev")
	head["source"] = "nope"
	if p := c.validate("Head", head); len(p) != 3 {
		t.Fatalf("the port missed: %v", p)
	}
}

// goldenFile is sdk/acp/testdata/trace/golden.json: every read's answer for
// one trajectory, per flavour.
type goldenFile struct {
	Connector map[string]json.RawMessage `json:"connector"`
	Engine    map[string]json.RawMessage `json:"engine"`
}

func golden(t *testing.T) goldenFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "sdk", "acp", "testdata", "trace", "golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g goldenFile
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}
