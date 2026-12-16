package main

// trace_shapes_test.go — the protocol's shapes in Go (D354): a strict
// validator over sdk/acp/testdata/trace/shapes.json (the table the JS
// validator, web/trace/model/validate.js, reads as shapes.js), so every
// answer this backend gives is held to docs/protocol/trace.md — no field
// missing, none the table lacks, every enum value, hash and ref as the
// grammar says, each event and source kind with exactly its fields — and
// golden.json's answers for the same reads, structure for structure.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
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

type shapeDef struct {
	Extends string       `json:"extends"`
	Fields  []shapeField `json:"fields"`
}

type kindFields struct {
	Required []string `json:"required"`
	Optional []string `json:"optional"`
}

type traceTable struct {
	RefKinds []string            `json:"refKinds"`
	Enums    map[string][]string `json:"enums"`
	Unions   map[string]struct {
		Has   string            `json:"has"`
		Yes   string            `json:"yes"`
		No    string            `json:"no"`
		By    string            `json:"by"`
		Cases map[string]string `json:"cases"`
		Else  string            `json:"else"`
	} `json:"unions"`
	Shapes      map[string]shapeDef   `json:"shapes"`
	EventFields map[string]kindFields `json:"eventFields"`
	ProvFields  map[string]kindFields `json:"provFields"`
	Reads       []struct {
		Name, Request, Answer string
	} `json:"reads"`
}

var (
	traceTableOnce sync.Once
	traceTableV    *traceTable
	traceDataDir   string
	traceTableErr  error
)

// traceTestdata is sdk/acp/testdata/trace, found through the module the
// build resolves the sdk to (the checkout's: tile-check's go.work).
func loadTraceTable(t *testing.T) (*traceTable, string) {
	t.Helper()
	traceTableOnce.Do(func() {
		out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/xbin-dev/xbin/sdk").Output()
		if err != nil {
			traceTableErr = fmt.Errorf("finding the sdk: %v", err)
			return
		}
		traceDataDir = filepath.Join(strings.TrimSpace(string(out)), "acp", "testdata", "trace")
		raw, err := os.ReadFile(filepath.Join(traceDataDir, "shapes.json"))
		if err != nil {
			traceTableErr = err
			return
		}
		traceTableV = &traceTable{}
		traceTableErr = json.Unmarshal(raw, traceTableV)
	})
	if traceTableErr != nil {
		t.Fatalf("the trace table: %v", traceTableErr)
	}
	return traceTableV, traceDataDir
}

var hashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// validateShape: the problems of v against type typ (strict).
func (tt *traceTable) validate(typ string, v any) []string {
	var out []string
	tt.check(typ, v, typ, &out)
	return out
}

func (tt *traceTable) check(typ string, v any, path string, out *[]string) {
	opt := strings.HasSuffix(typ, "?")
	typ = strings.TrimSuffix(typ, "?")
	nullable := false
	if strings.HasSuffix(typ, "|null") {
		nullable, typ = true, strings.TrimSuffix(typ, "|null")
	}
	if v == nil {
		if !nullable && !opt {
			*out = append(*out, path+": null or missing")
		}
		return
	}
	tt.core(typ, v, path, out)
}

func (tt *traceTable) core(typ string, v any, path string, out *[]string) {
	bad := func(what string) {
		b, _ := json.Marshal(v)
		*out = append(*out, fmt.Sprintf("%s: %.80s is not %s", path, b, what))
	}
	if m := regexp.MustCompile(`^(.*)\[(\d*)\]$`).FindStringSubmatch(typ); m != nil {
		arr, ok := v.([]any)
		if !ok {
			bad("an array")
			return
		}
		if m[2] != "" && fmt.Sprint(len(arr)) != m[2] {
			bad(m[2] + " items")
		}
		for i, x := range arr {
			if x == nil {
				*out = append(*out, fmt.Sprintf("%s[%d]: null", path, i))
				continue
			}
			tt.core(m[1], x, fmt.Sprintf("%s[%d]", path, i), out)
		}
		return
	}
	if m := regexp.MustCompile(`^map<(.+)>$`).FindStringSubmatch(typ); m != nil {
		obj, ok := v.(map[string]any)
		if !ok {
			bad("an object")
			return
		}
		for k, x := range obj {
			tt.core(m[1], x, path+"."+k, out)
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
		if f, ok := v.(float64); !ok || f != math.Trunc(f) {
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
		if s, ok := v.(string); !ok || !hashRE.MatchString(s) {
			bad("a hash")
		}
		return
	case "ref":
		s, ok := v.(string)
		k, id, cut := strings.Cut(s, ":")
		if !ok || !cut || id == "" || !slices.Contains(tt.RefKinds, k) {
			bad("a ref")
		}
		return
	}
	if vals, ok := tt.Enums[typ]; ok {
		if s, ok := v.(string); !ok || !slices.Contains(vals, s) {
			bad("a " + typ)
		}
		return
	}
	if u, ok := tt.Unions[typ]; ok {
		obj, ok := v.(map[string]any)
		if !ok {
			bad("an object")
			return
		}
		name := ""
		if u.Has != "" {
			if _, has := obj[u.Has]; has {
				name = u.Yes
			} else {
				name = u.No
			}
		} else {
			k, _ := obj[u.By].(string)
			if name = u.Cases[k]; name == "" {
				name = u.Else
			}
		}
		tt.shape(name, obj, path, out)
		return
	}
	if _, ok := tt.Shapes[typ]; ok {
		obj, ok := v.(map[string]any)
		if !ok {
			bad("an object (" + typ + ")")
			return
		}
		tt.shape(typ, obj, path, out)
		return
	}
	*out = append(*out, path+": the table has no type "+typ)
}

func (tt *traceTable) shape(name string, v map[string]any, path string, out *[]string) {
	sh := tt.Shapes[name]
	names := map[string]bool{}
	for _, f := range sh.Fields {
		names[f.Name] = true
		x, has := v[f.Name]
		if !has {
			if !f.Optional {
				*out = append(*out, path+"."+f.Name+": missing")
			}
			continue
		}
		tt.check(f.Type, x, path+"."+f.Name, out)
	}
	for k := range v {
		if !names[k] {
			*out = append(*out, path+"."+k+": not a field of "+name)
		}
	}
	var kinds map[string]kindFields
	own := map[string]bool{"kind": true}
	switch name {
	case "Event":
		kinds = tt.EventFields
		for _, f := range tt.Shapes["StepBase"].Fields {
			own[f.Name] = true
		}
	case "Prov":
		kinds = tt.ProvFields
	default:
		return
	}
	k, _ := v["kind"].(string)
	kf, ok := kinds[k]
	if !ok {
		return
	}
	for _, r := range kf.Required {
		if _, has := v[r]; !has {
			*out = append(*out, fmt.Sprintf("%s.%s: missing (a %s %s has it)", path, r, k, name))
		}
	}
	for key := range v {
		if !own[key] && !slices.Contains(kf.Required, key) && !slices.Contains(kf.Optional, key) {
			*out = append(*out, fmt.Sprintf("%s.%s: a %s %s has no %s", path, key, k, name, key))
		}
	}
}

// answerOf is the shape a read answers.
func (tt *traceTable) answerOf(read string) string {
	for _, r := range tt.Reads {
		if r.Name == read {
			return r.Answer
		}
	}
	return ""
}

// mustShape fails t when raw is not read's answer shape.
func mustShape(t *testing.T, read string, raw []byte) map[string]any {
	t.Helper()
	tt, _ := loadTraceTable(t)
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s: not JSON: %v", read, err)
	}
	if p := tt.validate(tt.answerOf(read), v); len(p) > 0 {
		sort.Strings(p)
		if len(p) > 20 {
			p = p[:20]
		}
		t.Fatalf("%s answers no %s:\n  %s\n%.600s", read, tt.answerOf(read), strings.Join(p, "\n  "), raw)
	}
	m, _ := v.(map[string]any)
	return m
}

// The validator itself agrees with golden.json: every answer of the
// engine trajectory there has its read's shape (if this failed, the
// validator, not the backend, would be wrong).
func TestTraceShapesValidatorOnGolden(t *testing.T) {
	tt, dir := loadTraceTable(t)
	raw, err := os.ReadFile(filepath.Join(dir, "golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]map[string]json.RawMessage
	_ = json.Unmarshal(raw, &g)
	n := 0
	for read, ans := range g["engine"] {
		if tt.answerOf(read) == "" {
			continue
		}
		var v any
		_ = json.Unmarshal(ans, &v)
		if m, ok := v.(map[string]any); ok && (read == "call" || read == "body" || read == "analysis") { // keyed by n, or id
			for _, c := range m {
				if p := tt.validate(tt.answerOf(read), c); len(p) > 0 {
					t.Fatalf("golden %s: %v", read, p[:min(5, len(p))])
				}
				n++
			}
			continue
		}
		if p := tt.validate(tt.answerOf(read), v); len(p) > 0 {
			t.Fatalf("golden %s: %v", read, p[:min(5, len(p))])
		}
		n++
	}
	if n < 6 {
		t.Fatalf("only %d golden answers checked", n)
	}
}

// goldenKeys is golden.json's engine answer of read: its top-level keys.
func goldenKeys(t *testing.T, read string) []string {
	t.Helper()
	_, dir := loadTraceTable(t)
	raw, err := os.ReadFile(filepath.Join(dir, "golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]map[string]json.RawMessage
	_ = json.Unmarshal(raw, &g)
	var v map[string]any
	_ = json.Unmarshal(g["engine"][read], &v)
	if read == "call" || read == "body" {
		for _, c := range v {
			v, _ = c.(map[string]any)
			break
		}
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// sameKeys: an answer has golden's top-level structure.
func sameKeys(t *testing.T, read string, m map[string]any) {
	t.Helper()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := goldenKeys(t, read); !slices.Equal(keys, want) {
		t.Fatalf("%s: keys %v, golden's %v", read, keys, want)
	}
}
