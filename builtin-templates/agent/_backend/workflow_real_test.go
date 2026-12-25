package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The scripts of testdata/workflows-real are real models' (2026-12-24),
// as they wrote them on the first try, each with what it was asked for. They
// are how the script's language is used, so whatever changes in it, they
// parse and run to their end: with every agent answering, and with every
// third one giving nothing; under a limit of tokens, and with none.
func TestWorkflowRealScripts(t *testing.T) {
	files, _ := filepath.Glob("testdata/workflows-real/*.js.txt")
	if len(files) < 10 {
		t.Fatalf("only %d scripts", len(files))
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".js.txt"), func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			_, args, _ := strings.Cut(string(b), "\n// args:")
			args, _, _ = strings.Cut(args, "\n")
			if args = strings.TrimSpace(args); argsLeftOut(string(b), args) {
				t.Error("taken for one whose args were forgotten")
			}
			for _, d := range []struct {
				every  int
				budget int64
			}{{0, 3_000_000}, {3, 3_000_000}, {0, 0}, {3, 0}} {
				n, every := 0, d.every
				v, err := wfDriveWithin(d.budget, string(b), args, func(c *workflowCall) string {
					if n++; every > 0 && n%every == 0 {
						return ""
					}
					if len(c.Opts.Schema) == 0 {
						return jsonText("Two findings, in prose.")
					}
					var s map[string]any
					_ = json.Unmarshal(c.Opts.Schema, &s)
					a := schemaSample(s)
					if _, faults := structuredAnswer(c.Opts.Schema, jsonText(a)); len(faults) > 0 {
						t.Fatalf("the sample doesn't fit: %v", faults)
					}
					return jsonText(a)
				})
				if err != nil {
					t.Fatal(err)
				}
				if v.failed != nil || !v.ended || n == 0 || len(v.result) < 3 {
					t.Errorf("%+v: %d agents, ended %v, failed %v, result %q", d, n, v.ended, v.failed, v.result)
				}
			}
		})
	}
}

// schemaSample is a value that fits s: two of each list, everything named.
func schemaSample(s map[string]any) any {
	if e, ok := s["enum"].([]any); ok && len(e) > 0 {
		return e[0]
	}
	if a, ok := s["anyOf"].([]any); ok && len(a) > 0 {
		m, _ := a[0].(map[string]any)
		return schemaSample(m)
	}
	kind, _ := s["type"].(string)
	if l, ok := s["type"].([]any); ok && len(l) > 0 {
		kind, _ = l[0].(string)
	}
	num := func(k string, d int) int {
		if v, ok := s[k].(float64); ok {
			return int(v)
		}
		return d
	}
	switch kind {
	case "array":
		m, _ := s["items"].(map[string]any)
		out := []any{}
		for i := 0; i < min(max(2, num("minItems", 0)), num("maxItems", 1000)); i++ {
			out = append(out, schemaSample(m))
		}
		return out
	case "integer", "number":
		return num("minimum", min(1, num("maximum", 1)))
	case "boolean":
		return true
	case "null":
		return nil
	case "string":
		return "some words"
	}
	o := map[string]any{}
	props, _ := s["properties"].(map[string]any)
	for k, v := range props {
		m, _ := v.(map[string]any)
		o[k] = schemaSample(m)
	}
	return o
}
