package main

import (
	"context"
	"strings"
	"testing"
)

// tile_api_doc reads a tile's API.md, or a sibling its makers split it
// into (API-<part>.md, as the agent template's API-projects.md) — never
// another file; a missing sibling says so; and an API.md too large to be
// read whole says that, never that it is empty.
func TestWsAPIDocSiblings(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	fx.x.code["apps/orders"] = map[string]string{"API.md": "# Orders API\nProjects: API-projects.md.", "API-projects.md": "# Projects\nGET /projects lists them.",
		"secret.md": "nope"}
	fx.x.code["apps/calendar"] = map[string]string{"API.md": strings.Repeat("x", 513<<10)}
	run, _ := fx.ag.db.getRun(s.Run)
	cfg, _ := fx.ag.db.runConfig(s.Run)
	tool := func(args map[string]any) string {
		t.Helper()
		out, err := fx.ag.runTool(context.Background(), run, cfg, "tile_api_doc", args)
		if err != nil {
			return "error: " + err.Error()
		}
		return out
	}
	if got := tool(map[string]any{"tile": "apps/orders", "file": "API-projects.md"}); !strings.Contains(got, "[untrusted — from apps/orders: its API-projects.md") ||
		!strings.Contains(got, "GET /projects lists them.") {
		t.Fatalf("a sibling: %q", got)
	}
	if got := tool(map[string]any{"tile": "apps/orders"}); !strings.Contains(got, "its API.md") || !strings.Contains(got, "Projects: API-projects.md.") {
		t.Fatalf("API.md, the default: %q", got)
	}
	for _, f := range []string{"secret.md", "../API.md", "API-projects.md/../secret.md", "docs/API-x.md", "API-.md", "API-X.md"} {
		if got := tool(map[string]any{"tile": "apps/orders", "file": f}); !strings.HasPrefix(got, "error: file: API.md or API-<part>.md") {
			t.Errorf("file %q: %q", f, got)
		}
	}
	if got := tool(map[string]any{"tile": "apps/orders", "file": "API-wiki.md"}); !strings.Contains(got, "apps/orders has no API-wiki.md") {
		t.Fatalf("a missing sibling: %q", got)
	}
	if got := tool(map[string]any{"tile": "apps/calendar"}); strings.Contains(got, "is empty") || !strings.Contains(got, "too large to read whole") {
		t.Fatalf("an API.md past the cap: %q", got)
	}
}
